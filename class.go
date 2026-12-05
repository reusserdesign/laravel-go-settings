package settings

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/str"
)

// class is what the package knows about a settings type, after
// spatie/laravel-settings' SettingsConfig.
type class struct {
	typ        reflect.Type
	group      string
	repository string
	cacheKey   string
	properties []property
	defaults   map[string]any
}

// property is one of a settings class's fields.
type property struct {
	name      string
	index     []int
	cast      Cast
	encrypted bool
}

// classOf reads settings type t, with casts for the types in global.
func classOf(t reflect.Type, global ...map[reflect.Type]Cast) (*class, error) {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("settings: %v isn't a struct, so it can't be a settings class", t)
	}
	zero := reflect.New(t).Elem().Interface()
	s, ok := zero.(Settings)
	if !ok {
		return nil, fmt.Errorf("settings: %v has no Group() string method on its value", t)
	}

	c := &class{typ: t, group: s.Group(), cacheKey: typeName(t)}
	if c.group == "" || strings.Contains(c.group, ".") {
		return nil, fmt.Errorf("settings: %v's group %q must be a name without dots", t, c.group)
	}
	if r, ok := zero.(interface{ Repository() string }); ok {
		c.repository = r.Repository()
	}
	if k, ok := zero.(interface{ CacheKey() string }); ok && k.CacheKey() != "" {
		c.cacheKey = k.CacheKey()
	}
	var casts map[string]Cast
	if k, ok := zero.(interface{ Casts() map[string]Cast }); ok {
		casts = k.Casts()
	}
	var encrypted []string
	if e, ok := zero.(interface{ Encrypted() []string }); ok {
		encrypted = e.Encrypted()
	}
	if d, ok := zero.(interface{ Defaults() map[string]any }); ok {
		c.defaults = d.Defaults()
	}

	for _, field := range reflect.VisibleFields(t) {
		if !field.IsExported() || len(field.Index) > 1 {
			continue
		}
		name, skip := propertyName(field)
		if skip {
			continue
		}
		if slices.ContainsFunc(c.properties, func(p property) bool { return p.name == name }) {
			return nil, fmt.Errorf("settings: %v has two properties named %q", t, name)
		}
		p := property{
			name:      name,
			index:     field.Index,
			encrypted: slices.Contains(encrypted, name) || slices.Contains(tagOptions(field), "encrypted"),
		}
		if cast, ok := casts[name]; ok {
			p.cast = cast
		} else if len(global) > 0 {
			p.cast = global[0][field.Type]
		}
		c.properties = append(c.properties, p)
	}
	for name := range casts {
		if c.property(name) == nil {
			return nil, fmt.Errorf("settings: %v casts %q, which isn't one of its properties", t, name)
		}
	}
	for name := range c.defaults {
		if c.property(name) == nil {
			return nil, fmt.Errorf("settings: %v has a default for %q, which isn't one of its properties", t, name)
		}
	}

	return c, nil
}

// propertyName returns the name a field is stored under: its json name, or
// else its name in snake case. skip reports a field tagged json:"-" or
// settings:"-".
func propertyName(field reflect.StructField) (name string, skip bool) {
	if field.Tag.Get("settings") == "-" {
		return "", true
	}
	tag := field.Tag.Get("json")
	if tag == "-" {
		return "", true
	}
	if name, _, _ = strings.Cut(tag, ","); name != "" {
		return name, false
	}

	return str.Snake(field.Name), false
}

// tagOptions returns the options in a field's settings tag, such as
// encrypted.
func tagOptions(field reflect.StructField) []string {
	tag := field.Tag.Get("settings")
	if tag == "" {
		return nil
	}

	return strings.Split(tag, ",")
}

func (c *class) property(name string) *property {
	for i := range c.properties {
		if c.properties[i].name == name {
			return &c.properties[i]
		}
	}

	return nil
}

// names returns the names of the class's properties.
func (c *class) names() []string {
	names := make([]string, len(c.properties))
	for i, p := range c.properties {
		names[i] = p.name
	}

	return names
}

// typeName names a Go type as its package path and name, as a PHP class's
// name includes its namespace.
func typeName(t reflect.Type) string {
	if t.PkgPath() == "" {
		return t.String()
	}

	return t.PkgPath() + "." + t.Name()
}
