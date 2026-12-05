package settings

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

// Cast converts a property between its field and the payload stored in the
// repository, after spatie/laravel-settings' SettingsCast. Properties without
// a cast use encoding/json, so a type of your own may also implement
// json.Marshaler and json.Unmarshaler instead.
//
// A null payload is stored and read as the field's zero value without the
// cast, as is a nil pointer field.
type Cast interface {
	// Get returns the field's value for payload, the stored JSON.
	Get(payload json.RawMessage) (any, error)
	// Set returns the payload to store for value, the field's value with any
	// pointer removed, which encoding/json then encodes.
	Set(value any) (any, error)
}

// CastFunc returns a Cast for properties of type T from two functions.
func CastFunc[T any](get func(payload json.RawMessage) (T, error), set func(value T) (any, error)) Cast {
	return funcCast[T]{get: get, set: set}
}

type funcCast[T any] struct {
	get func(json.RawMessage) (T, error)
	set func(T) (any, error)
}

func (c funcCast[T]) Get(payload json.RawMessage) (any, error) { return c.get(payload) }

func (c funcCast[T]) Set(value any) (any, error) {
	v, ok := value.(T)
	if !ok {
		return nil, fmt.Errorf("settings: the cast for %v can't store a %T", reflect.TypeFor[T](), value)
	}

	return c.set(v)
}

// TimeCast stores a time.Time as a string in DATE_ATOM (RFC 3339) format, as
// spatie/laravel-settings' DateTimeInterfaceCast does, and reads RFC 3339
// times with or without fractions, and SQL dates and times.
type TimeCast struct{}

// timeLayouts are the layouts TimeCast reads, in the order it tries them.
var timeLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05", time.DateOnly}

// Get parses the stored time.
func (TimeCast) Get(payload json.RawMessage) (any, error) {
	var s string
	if err := json.Unmarshal(payload, &s); err != nil {
		return nil, fmt.Errorf("settings: a time is stored as a string, not %s", payload)
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}

	return nil, fmt.Errorf("settings: %q isn't a time", s)
}

// Set formats the time.
func (TimeCast) Set(value any) (any, error) {
	t, ok := value.(time.Time)
	if !ok {
		return nil, fmt.Errorf("settings: TimeCast can't store a %T", value)
	}

	return t.Format(time.RFC3339), nil
}

// DurationCast stores a time.Duration as a Go duration string, such as
// "1h30m0s". It reads those, and numbers as seconds.
type DurationCast struct{}

// Get parses the stored duration.
func (DurationCast) Get(payload json.RawMessage) (any, error) {
	var s string
	if err := json.Unmarshal(payload, &s); err == nil {
		d, err := time.ParseDuration(s)
		if err != nil {
			return nil, fmt.Errorf("settings: %q isn't a duration", s)
		}
		return d, nil
	}
	var seconds float64
	if err := json.Unmarshal(payload, &seconds); err != nil {
		return nil, fmt.Errorf("settings: a duration is stored as a string or a number of seconds, not %s", payload)
	}

	return time.Duration(seconds * float64(time.Second)), nil
}

// Set formats the duration.
func (DurationCast) Set(value any) (any, error) {
	d, ok := value.(time.Duration)
	if !ok {
		return nil, fmt.Errorf("settings: DurationCast can't store a %T", value)
	}

	return d.String(), nil
}

// LocationCast stores a *time.Location by its name, such as
// "Europe/Brussels", as spatie/laravel-settings' DateTimeZoneCast does.
type LocationCast struct{}

// Get loads the stored location.
func (LocationCast) Get(payload json.RawMessage) (any, error) {
	var name string
	if err := json.Unmarshal(payload, &name); err != nil {
		return nil, fmt.Errorf("settings: a time zone is stored as a string, not %s", payload)
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}

	return location, nil
}

// Set names the location.
func (LocationCast) Set(value any) (any, error) {
	switch location := value.(type) {
	case time.Location:
		return location.String(), nil
	case *time.Location:
		return location.String(), nil
	}

	return nil, fmt.Errorf("settings: LocationCast can't store a %T", value)
}

// encodeWith returns the JSON payload for value, through cast when there is
// one. A nil value, or a nil pointer, is null.
func encodeWith(cast Cast, value reflect.Value) (json.RawMessage, error) {
	if !value.IsValid() {
		return json.RawMessage("null"), nil
	}
	if cast != nil {
		for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
			if value.IsNil() {
				return json.RawMessage("null"), nil
			}
			value = value.Elem()
		}
		payload, err := cast.Set(value.Interface())
		if err != nil {
			return nil, err
		}
		return json.Marshal(payload)
	}

	return json.Marshal(value.Interface())
}

// decodeInto sets field from payload, through cast when there is one.
func decodeInto(cast Cast, payload json.RawMessage, field reflect.Value) error {
	if isNull(payload) {
		field.SetZero()
		return nil
	}
	if cast == nil {
		target := reflect.New(field.Type())
		if err := json.Unmarshal(payload, target.Interface()); err != nil {
			return err
		}
		field.Set(target.Elem())
		return nil
	}
	value, err := cast.Get(payload)
	if err != nil {
		return err
	}

	return assign(field, value)
}

// assign sets field to value, taking or adding a pointer as the field needs,
// or else converting it through JSON.
func assign(field reflect.Value, value any) error {
	if value == nil {
		field.SetZero()
		return nil
	}
	v := reflect.ValueOf(value)
	switch t := field.Type(); {
	case v.Type().AssignableTo(t):
		field.Set(v)
	case t.Kind() == reflect.Pointer && v.Type().AssignableTo(t.Elem()):
		pointer := reflect.New(t.Elem())
		pointer.Elem().Set(v)
		field.Set(pointer)
	case v.Kind() == reflect.Pointer && !v.IsNil() && v.Elem().Type().AssignableTo(t):
		field.Set(v.Elem())
	case v.Type().ConvertibleTo(t) && v.Kind() != reflect.String && t.Kind() != reflect.String:
		field.Set(v.Convert(t))
	default:
		payload, err := json.Marshal(value)
		if err != nil {
			return err
		}
		target := reflect.New(t)
		if err := json.Unmarshal(payload, target.Interface()); err != nil {
			return fmt.Errorf("a %T can't be stored in a %v", value, t)
		}
		field.Set(target.Elem())
	}

	return nil
}

func isNull(payload json.RawMessage) bool {
	return len(payload) == 0 || string(payload) == "null"
}
