package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"slices"

	"go.laravel.com/event"
)

// Get returns the settings of class T, from the cache when it's on, or else
// from T's repository, after resolving a settings class from Laravel's
// container. A faked T, through [Fake], returns a copy of the fake.
//
// It returns a [*MissingSettingsError] when the repository lacks a property
// that T has no default for.
func Get[T Settings](ctx context.Context) (*T, error) {
	m := From(ctx)
	c, err := m.class(reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	if fake, ok := m.fakes.Load(c.typ); ok {
		copied := *fake.(*T)
		return &copied, nil
	}

	settings := new(T)
	if err := m.load(ctx, c, reflect.ValueOf(settings).Elem()); err != nil {
		return nil, err
	}

	return settings, nil
}

// Refresh reloads settings from their repository, after Settings::refresh,
// so changes made elsewhere since they were loaded show.
func Refresh[T Settings](ctx context.Context, settings *T) error {
	m := From(ctx)
	c, err := m.class(reflect.TypeFor[T]())
	if err != nil {
		return err
	}
	dst := reflect.ValueOf(settings).Elem()
	if err := m.loadFromRepository(ctx, c, dst); err != nil {
		return err
	}
	if cache := m.cacheConfig(c); cache.Enabled {
		if err := m.putCache(ctx, c, cache, dst); err != nil {
			return err
		}
	}

	return event.Dispatch(ctx, SettingsLoaded{Settings: settings})
}

// load fills dst from the cache when it's on and holds the settings, or else
// from the repository, caching what it read.
func (m *Manager) load(ctx context.Context, c *class, dst reflect.Value) error {
	cache := m.cacheConfig(c)
	if cache.Enabled {
		found, err := m.loadFromCache(ctx, c, cache, dst)
		if err != nil {
			slog.ErrorContext(ctx, "Could not load settings from the cache.", "settings", typeName(c.typ), "error", err)
			dst.SetZero()
		}
		if found && err == nil {
			return event.Dispatch(ctx, SettingsLoaded{Settings: dst.Addr().Interface(), LoadedFromCache: true})
		}
	}

	if err := m.loadFromRepository(ctx, c, dst); err != nil {
		return err
	}
	if cache.Enabled {
		if err := m.putCache(ctx, c, cache, dst); err != nil {
			return err
		}
	}

	return event.Dispatch(ctx, SettingsLoaded{Settings: dst.Addr().Interface()})
}

// loadFromRepository fills dst from the class's repository, then defaults.
func (m *Manager) loadFromRepository(ctx context.Context, c *class, dst reflect.Value) error {
	repository, err := m.repository(c.repository)
	if err != nil {
		return err
	}
	stored, err := repository.PropertiesInGroup(ctx, c.group)
	if err != nil {
		return err
	}
	properties, err := decrypted(ctx, c, stored, c.names())
	if err != nil {
		return err
	}
	if err := event.Dispatch(ctx, LoadingSettings{Class: c.typ, Group: c.group, Properties: properties}); err != nil {
		return err
	}

	var missing, defaulted []string
	for _, p := range c.properties {
		if _, ok := properties[p.name]; ok {
			continue
		}
		if _, ok := c.defaults[p.name]; ok {
			defaulted = append(defaulted, p.name)
		} else {
			missing = append(missing, p.name)
		}
	}
	if len(missing) > 0 {
		return &MissingSettingsError{Class: typeName(c.typ), Properties: missing, Operation: "loading"}
	}

	if err := decode(c, properties, dst); err != nil {
		return err
	}
	for _, name := range defaulted {
		if err := assign(dst.FieldByIndex(c.property(name).index), c.defaults[name]); err != nil {
			return fmt.Errorf("settings: the default for %s of %s: %w", name, typeName(c.typ), err)
		}
	}

	return nil
}

// decrypted returns the stored payloads of the properties called names, with
// encrypted ones decrypted.
func decrypted(ctx context.Context, c *class, stored map[string]json.RawMessage, names []string) (map[string]json.RawMessage, error) {
	properties := make(map[string]json.RawMessage, len(names))
	for _, name := range names {
		payload, ok := stored[name]
		p := c.property(name)
		if !ok || p == nil {
			continue
		}
		if p.encrypted {
			var err error
			if payload, err = decryptPayload(ctx, payload); err != nil {
				return nil, fmt.Errorf("settings: decrypting %s of %s: %w", name, typeName(c.typ), err)
			}
		}
		properties[name] = payload
	}

	return properties, nil
}

// decode sets dst's fields from the payloads of properties, leaving the
// fields of properties it doesn't hold alone.
func decode(c *class, properties map[string]json.RawMessage, dst reflect.Value) error {
	for _, p := range c.properties {
		payload, ok := properties[p.name]
		if !ok {
			continue
		}
		if err := decodeInto(p.cast, payload, dst.FieldByIndex(p.index)); err != nil {
			return fmt.Errorf("settings: reading %s of %s: %w", p.name, typeName(c.typ), err)
		}
	}

	return nil
}

// encode returns the payloads to store for src's properties called names,
// with encrypted ones encrypted.
func encode(ctx context.Context, c *class, src reflect.Value, names []string) (map[string]json.RawMessage, error) {
	payloads := make(map[string]json.RawMessage, len(names))
	for _, p := range c.properties {
		if !slices.Contains(names, p.name) {
			continue
		}
		payload, err := encodeWith(p.cast, src.FieldByIndex(p.index))
		if err != nil {
			return nil, fmt.Errorf("settings: storing %s of %s: %w", p.name, typeName(c.typ), err)
		}
		if p.encrypted {
			if payload, err = encryptPayload(ctx, payload); err != nil {
				return nil, fmt.Errorf("settings: encrypting %s of %s: %w", p.name, typeName(c.typ), err)
			}
		}
		payloads[p.name] = payload
	}

	return payloads, nil
}
