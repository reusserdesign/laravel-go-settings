package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Migrator changes the properties stored in a repository, after
// spatie/laravel-settings' SettingsMigrator. Settings migrations use it to
// add, rename, update, encrypt and delete properties, which they name as
// group.name:
//
//	func createGeneralSettings(ctx context.Context) error {
//		var migrator settings.Migrator
//
//		return migrator.InGroup(ctx, "general", func(group *settings.Blueprint) {
//			group.Add("site_name", "Spatie")
//			group.AddEncrypted("api_key", "")
//		})
//	}
//
// A settings migration's ctx carries the transaction that records it, so the
// database repository's changes roll back with it.
//
// When a registered settings class has a group's property, values of the
// property's type go through its cast, as do time.Time, time.Duration and
// *time.Location values through the global casts.
type Migrator struct {
	// Repository names the repository to change, or the default one when
	// empty.
	Repository string
}

// target is a property a migration names: its group and name.
type target struct {
	group, name string
}

func parseProperty(property string) (target, error) {
	group, name, ok := strings.Cut(property, ".")
	if !ok || group == "" || name == "" || strings.Contains(name, ".") {
		return target{}, fmt.Errorf("%w: %q", ErrInvalidSettingName, property)
	}

	return target{group: group, name: name}, nil
}

func (m Migrator) repository(ctx context.Context) (Repository, error) {
	return From(ctx).repository(m.Repository)
}

// Exists reports whether the property exists.
func (m Migrator) Exists(ctx context.Context, property string) (bool, error) {
	t, err := parseProperty(property)
	if err != nil {
		return false, err
	}
	repository, err := m.repository(ctx)
	if err != nil {
		return false, err
	}

	return repository.PropertyExists(ctx, t.group, t.name)
}

// Add adds a property with value. It returns a [*SettingAlreadyExistsError]
// when the property exists.
func (m Migrator) Add(ctx context.Context, property string, value any) error {
	return m.add(ctx, property, value, false)
}

// AddEncrypted adds a property with value, encrypted.
func (m Migrator) AddEncrypted(ctx context.Context, property string, value any) error {
	return m.add(ctx, property, value, true)
}

func (m Migrator) add(ctx context.Context, property string, value any, encrypted bool) error {
	t, repository, err := m.existing(ctx, property)
	if err != nil {
		return err
	}
	exists, err := repository.PropertyExists(ctx, t.group, t.name)
	if err != nil {
		return err
	}
	if exists {
		return &SettingAlreadyExistsError{Property: property}
	}
	payload, err := encodeValue(ctx, t, value)
	if err != nil {
		return err
	}
	if encrypted {
		if payload, err = encryptPayload(ctx, payload); err != nil {
			return err
		}
	}

	return repository.CreateProperty(ctx, t.group, t.name, payload, false)
}

// Rename renames a property, keeping its value and whether it's locked.
func (m Migrator) Rename(ctx context.Context, from, to string) error {
	source, repository, err := m.existing(ctx, from)
	if err != nil {
		return err
	}
	destination, err := parseProperty(to)
	if err != nil {
		return err
	}
	exists, err := repository.PropertyExists(ctx, source.group, source.name)
	if err != nil {
		return err
	}
	if !exists {
		return &SettingDoesNotExistError{Property: from, Operation: "renaming", To: to}
	}
	if exists, err = repository.PropertyExists(ctx, destination.group, destination.name); err != nil {
		return err
	} else if exists {
		return &SettingAlreadyExistsError{Property: to, From: from}
	}
	payload, err := repository.PropertyPayload(ctx, source.group, source.name)
	if err != nil {
		return err
	}
	locked, err := repository.LockedProperties(ctx, source.group)
	if err != nil {
		return err
	}
	isLocked := false
	for _, name := range locked {
		isLocked = isLocked || name == source.name
	}
	if err := repository.CreateProperty(ctx, destination.group, destination.name, payload, isLocked); err != nil {
		return err
	}

	return repository.DeleteProperty(ctx, source.group, source.name)
}

// Delete deletes a property. It returns a [*SettingDoesNotExistError] when
// the property doesn't exist.
func (m Migrator) Delete(ctx context.Context, property string) error {
	t, repository, err := m.existing(ctx, property)
	if err != nil {
		return err
	}
	exists, err := repository.PropertyExists(ctx, t.group, t.name)
	if err != nil {
		return err
	}
	if !exists {
		return &SettingDoesNotExistError{Property: property, Operation: "deleting"}
	}

	return repository.DeleteProperty(ctx, t.group, t.name)
}

// DeleteIfExists deletes a property when it exists.
func (m Migrator) DeleteIfExists(ctx context.Context, property string) error {
	t, repository, err := m.existing(ctx, property)
	if err != nil {
		return err
	}
	exists, err := repository.PropertyExists(ctx, t.group, t.name)
	if err != nil || !exists {
		return err
	}

	return repository.DeleteProperty(ctx, t.group, t.name)
}

// Update replaces a property's value with what update returns for it. The
// value is decoded into V, such as string or time.Time.
func (m Migrator) Update[V any](ctx context.Context, property string, update func(value V) V) error {
	return m.update(ctx, property, false, func(payload json.RawMessage, t target) (json.RawMessage, error) {
		var value V
		if err := decodeValue(ctx, t, payload, reflect.ValueOf(&value).Elem()); err != nil {
			return nil, err
		}

		return encodeValue(ctx, t, update(value))
	})
}

// UpdateEncrypted replaces an encrypted property's value with what update
// returns for it, keeping it encrypted.
func (m Migrator) UpdateEncrypted[V any](ctx context.Context, property string, update func(value V) V) error {
	return m.update(ctx, property, true, func(payload json.RawMessage, t target) (json.RawMessage, error) {
		var value V
		if err := decodeValue(ctx, t, payload, reflect.ValueOf(&value).Elem()); err != nil {
			return nil, err
		}

		return encodeValue(ctx, t, update(value))
	})
}

// Encrypt encrypts a property's stored value.
func (m Migrator) Encrypt(ctx context.Context, property string) error {
	return m.update(ctx, property, false, func(payload json.RawMessage, _ target) (json.RawMessage, error) {
		return encryptPayload(ctx, payload)
	})
}

// Decrypt decrypts a property's stored value.
func (m Migrator) Decrypt(ctx context.Context, property string) error {
	return m.update(ctx, property, false, func(payload json.RawMessage, _ target) (json.RawMessage, error) {
		return decryptPayload(ctx, payload)
	})
}

// update replaces a property's payload with what change returns for it,
// decrypting it first and encrypting the result when encrypted is set.
func (m Migrator) update(ctx context.Context, property string, encrypted bool, change func(payload json.RawMessage, t target) (json.RawMessage, error)) error {
	t, repository, err := m.existing(ctx, property)
	if err != nil {
		return err
	}
	exists, err := repository.PropertyExists(ctx, t.group, t.name)
	if err != nil {
		return err
	}
	if !exists {
		return &SettingDoesNotExistError{Property: property, Operation: "editing"}
	}
	payload, err := repository.PropertyPayload(ctx, t.group, t.name)
	if err != nil {
		return err
	}
	if encrypted {
		if payload, err = decryptPayload(ctx, payload); err != nil {
			return err
		}
	}
	if payload, err = change(payload, t); err != nil {
		return err
	}
	if encrypted {
		if payload, err = encryptPayload(ctx, payload); err != nil {
			return err
		}
	}

	return repository.UpdatePropertiesPayload(ctx, t.group, map[string]json.RawMessage{t.name: payload})
}

// existing parses property and returns the repository.
func (m Migrator) existing(ctx context.Context, property string) (target, Repository, error) {
	t, err := parseProperty(property)
	if err != nil {
		return target{}, nil, err
	}
	repository, err := m.repository(ctx)

	return t, repository, err
}

// InGroup calls define with a [Blueprint] for group, whose methods take
// property names without the group, and returns the first error of the
// changes it made. Changes after a failed one are skipped.
func (m Migrator) InGroup(ctx context.Context, group string, define func(group *Blueprint)) error {
	b := &Blueprint{ctx: ctx, migrator: m, group: group}
	define(b)

	return b.err
}

// castFor returns the cast for values of type value of the property t: the
// registered settings class's cast when the value has the property's type,
// or else the global cast for the value's type.
func castFor(ctx context.Context, t target, value reflect.Type) Cast {
	m := From(ctx)
	if classes, err := m.registered(); err == nil {
		if c, ok := classes[t.group]; ok {
			if p := c.property(t.name); p != nil && p.cast != nil {
				field := c.typ.FieldByIndex(p.index).Type
				if value == field || (field.Kind() == reflect.Pointer && value == field.Elem()) || (value.Kind() == reflect.Pointer && value.Elem() == field) {
					return p.cast
				}
			}
		}
	}
	if value == nil {
		return nil
	}
	if cast, ok := m.config.Casts[value]; ok {
		return cast
	}

	return nil
}

// encodeValue returns the payload for a migration's value of property t.
func encodeValue(ctx context.Context, t target, value any) (json.RawMessage, error) {
	if value == nil {
		return json.RawMessage("null"), nil
	}
	v := reflect.ValueOf(value)

	return encodeWith(castFor(ctx, t, v.Type()), v)
}

// decodeValue sets dst from the payload of property t.
func decodeValue(ctx context.Context, t target, payload json.RawMessage, dst reflect.Value) error {
	return decodeInto(castFor(ctx, t, dst.Type()), payload, dst)
}

// Blueprint changes the properties of one group, after
// spatie/laravel-settings' SettingsBlueprint. [Migrator.InGroup] returns the
// first error.
type Blueprint struct {
	ctx      context.Context
	migrator Migrator
	group    string
	err      error
}

func (b *Blueprint) property(name string) string {
	return b.group + "." + name
}

func (b *Blueprint) do(change func() error) {
	if b.err == nil {
		b.err = change()
	}
}

// Add adds a property with value.
func (b *Blueprint) Add(name string, value any) {
	b.do(func() error { return b.migrator.Add(b.ctx, b.property(name), value) })
}

// AddEncrypted adds a property with value, encrypted.
func (b *Blueprint) AddEncrypted(name string, value any) {
	b.do(func() error { return b.migrator.AddEncrypted(b.ctx, b.property(name), value) })
}

// Rename renames a property within the group.
func (b *Blueprint) Rename(from, to string) {
	b.do(func() error { return b.migrator.Rename(b.ctx, b.property(from), b.property(to)) })
}

// Delete deletes a property.
func (b *Blueprint) Delete(name string) {
	b.do(func() error { return b.migrator.Delete(b.ctx, b.property(name)) })
}

// DeleteIfExists deletes a property when it exists.
func (b *Blueprint) DeleteIfExists(name string) {
	b.do(func() error { return b.migrator.DeleteIfExists(b.ctx, b.property(name)) })
}

// Update replaces a property's value with what update returns for it.
func (b *Blueprint) Update[V any](name string, update func(value V) V) {
	b.do(func() error { return b.migrator.Update[V](b.ctx, b.property(name), update) })
}

// UpdateEncrypted replaces an encrypted property's value with what update
// returns for it.
func (b *Blueprint) UpdateEncrypted[V any](name string, update func(value V) V) {
	b.do(func() error { return b.migrator.UpdateEncrypted[V](b.ctx, b.property(name), update) })
}

// Encrypt encrypts a property's stored value.
func (b *Blueprint) Encrypt(name string) {
	b.do(func() error { return b.migrator.Encrypt(b.ctx, b.property(name)) })
}

// Decrypt decrypts a property's stored value.
func (b *Blueprint) Decrypt(name string) {
	b.do(func() error { return b.migrator.Decrypt(b.ctx, b.property(name)) })
}

// Err returns the first error of the group's changes so far.
func (b *Blueprint) Err() error {
	return b.err
}
