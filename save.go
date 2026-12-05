package settings

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"go.laravel.com/event"
)

// Save stores settings in their repository, after Settings::save. Locked
// properties keep the repository's values, which Save copies into settings.
// It refreshes the cache when it's on.
//
// It returns a [*MissingSettingsError] when the repository lacks any of the
// properties, such as one that loaded from a default: add it with a settings
// migration first.
func Save[T Settings](ctx context.Context, settings *T) error {
	m := From(ctx)
	c, err := m.class(reflect.TypeFor[T]())
	if err != nil {
		return err
	}
	repository, err := m.repository(c.repository)
	if err != nil {
		return err
	}
	stored, err := repository.PropertiesInGroup(ctx, c.group)
	if err != nil {
		return err
	}
	var missing []string
	for _, p := range c.properties {
		if _, ok := stored[p.name]; !ok {
			missing = append(missing, p.name)
		}
	}
	if len(missing) > 0 {
		return &MissingSettingsError{Class: typeName(c.typ), Properties: missing, Operation: "saving"}
	}

	properties, err := decrypted(ctx, c, stored, c.names())
	if err != nil {
		return err
	}
	original := new(T)
	if err := decode(c, properties, reflect.ValueOf(original).Elem()); err != nil {
		return err
	}
	if err := event.Dispatch(ctx, SavingSettings{Settings: settings, OriginalValues: original}); err != nil {
		return err
	}

	locked, err := repository.LockedProperties(ctx, c.group)
	if err != nil {
		return err
	}
	var unlocked []string
	for _, name := range c.names() {
		if !slices.Contains(locked, name) {
			unlocked = append(unlocked, name)
		}
	}
	src := reflect.ValueOf(settings).Elem()
	payloads, err := encode(ctx, c, src, unlocked)
	if err != nil {
		return err
	}
	if err := repository.UpdatePropertiesPayload(ctx, c.group, payloads); err != nil {
		return err
	}
	keep := make(map[string]struct{}, len(locked))
	for _, name := range locked {
		keep[name] = struct{}{}
	}
	for _, p := range c.properties {
		if _, ok := keep[p.name]; ok {
			src.FieldByIndex(p.index).Set(reflect.ValueOf(original).Elem().FieldByIndex(p.index))
		}
	}

	if _, ok := m.fakes.Load(c.typ); ok {
		copied := *settings
		m.fakes.Store(c.typ, &copied)
	}
	if cache := m.cacheConfig(c); cache.Enabled {
		if err := m.putCache(ctx, c, cache, src); err != nil {
			return err
		}
	}

	return event.Dispatch(ctx, SettingsSaved{Settings: settings})
}

// Lock locks properties of T, after Settings::lock, so saving T leaves them
// as the repository has them.
func Lock[T Settings](ctx context.Context, properties ...string) error {
	c, repository, err := classAndRepository[T](ctx)
	if err != nil {
		return err
	}

	return repository.LockProperties(ctx, c.group, properties)
}

// Unlock unlocks properties of T, after Settings::unlock.
func Unlock[T Settings](ctx context.Context, properties ...string) error {
	c, repository, err := classAndRepository[T](ctx)
	if err != nil {
		return err
	}

	return repository.UnlockProperties(ctx, c.group, properties)
}

// LockedProperties returns T's locked properties, after
// Settings::getLockedProperties.
func LockedProperties[T Settings](ctx context.Context) ([]string, error) {
	c, repository, err := classAndRepository[T](ctx)
	if err != nil {
		return nil, err
	}

	return repository.LockedProperties(ctx, c.group)
}

// IsLocked reports whether T's property is locked.
func IsLocked[T Settings](ctx context.Context, property string) (bool, error) {
	locked, err := LockedProperties[T](ctx)

	return slices.Contains(locked, property), err
}

// IsUnlocked reports whether T's property isn't locked.
func IsUnlocked[T Settings](ctx context.Context, property string) (bool, error) {
	locked, err := IsLocked[T](ctx, property)

	return !locked, err
}

func classAndRepository[T Settings](ctx context.Context) (*class, Repository, error) {
	m := From(ctx)
	c, err := m.class(reflect.TypeFor[T]())
	if err != nil {
		return nil, nil, err
	}
	repository, err := m.repository(c.repository)

	return c, repository, err
}

// Fill sets the properties of settings named in values, after
// Settings::fill, converting each value to its field's type, such as from a
// form's input. It doesn't save them.
func Fill[T Settings](settings *T, values map[string]any) error {
	c, err := classOf(reflect.TypeFor[T]())
	if err != nil {
		return err
	}
	dst := reflect.ValueOf(settings).Elem()
	for name, value := range values {
		p := c.property(name)
		if p == nil {
			return fmt.Errorf("settings: %s has no property %q", typeName(c.typ), name)
		}
		if err := assign(dst.FieldByIndex(p.index), value); err != nil {
			return fmt.Errorf("settings: filling %s of %s: %w", name, typeName(c.typ), err)
		}
	}

	return nil
}

// Fake makes [Get] return settings of class T with values, by property name,
// after Settings::fake. Properties values leaves out are read from the
// repository when loadMissing is set, or else it returns a
// [*MissingSettingsError]. Use the settingstest package in tests.
func Fake[T Settings](ctx context.Context, values map[string]any, loadMissing bool) (*T, error) {
	m := From(ctx)
	c, err := m.class(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	settings := new(T)
	if err := Fill(settings, values); err != nil {
		return nil, err
	}
	var missing []string
	for _, name := range c.names() {
		if _, ok := values[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		if !loadMissing {
			return nil, &MissingSettingsError{Class: typeName(c.typ), Properties: missing, Operation: "loading fake"}
		}
		repository, err := m.repository(c.repository)
		if err != nil {
			return nil, err
		}
		stored, err := repository.PropertiesInGroup(ctx, c.group)
		if err != nil {
			return nil, err
		}
		properties, err := decrypted(ctx, c, stored, missing)
		if err != nil {
			return nil, err
		}
		if err := decode(c, properties, reflect.ValueOf(settings).Elem()); err != nil {
			return nil, err
		}
	}

	copied := *settings
	m.fakes.Store(c.typ, &copied)

	return settings, nil
}

// Unfake stops faking T, so [Get] reads it from its repository again.
func Unfake[T Settings](ctx context.Context) {
	From(ctx).fakes.Delete(reflect.TypeFor[T]())
}

// FakeValue makes [Get] return copies of value, a complete T.
func FakeValue[T Settings](ctx context.Context, value T) {
	copied := value
	From(ctx).fakes.Store(reflect.TypeFor[T](), &copied)
}
