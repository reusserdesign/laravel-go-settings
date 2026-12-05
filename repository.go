package settings

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/redis"
)

// Repository stores settings' properties by group and name, after
// spatie/laravel-settings' SettingsRepository. Payloads are JSON.
type Repository interface {
	// PropertiesInGroup returns the payload of every property in group.
	PropertiesInGroup(ctx context.Context, group string) (map[string]json.RawMessage, error)
	// PropertyExists reports whether group has the property name.
	PropertyExists(ctx context.Context, group, name string) (bool, error)
	// PropertyPayload returns the payload of a property.
	PropertyPayload(ctx context.Context, group, name string) (json.RawMessage, error)
	// CreateProperty adds a property to group.
	CreateProperty(ctx context.Context, group, name string, payload json.RawMessage, locked bool) error
	// UpdatePropertiesPayload sets the payloads of properties in group,
	// adding any it doesn't have.
	UpdatePropertiesPayload(ctx context.Context, group string, properties map[string]json.RawMessage) error
	// DeleteProperty removes a property from group.
	DeleteProperty(ctx context.Context, group, name string) error
	// LockProperties locks properties of group, so saving settings leaves
	// them unchanged.
	LockProperties(ctx context.Context, group string, names []string) error
	// UnlockProperties unlocks properties of group.
	UnlockProperties(ctx context.Context, group string, names []string) error
	// LockedProperties returns the names of group's locked properties.
	LockedProperties(ctx context.Context, group string) ([]string, error)
}

// DatabaseRepository stores settings in a table with group, name, locked and
// payload columns, which the package's migration creates: the same table as
// spatie/laravel-settings, so a PHP and a Go application can share it.
type DatabaseRepository struct {
	// Table is settings unless set.
	Table string
	// Connection names the database connection, or the default one when
	// empty.
	Connection string
}

type settingRow struct {
	Name    string                   `db:"name"`
	Payload db.JSON[json.RawMessage] `db:"payload"`
}

func (r *DatabaseRepository) query(ctx context.Context) (context.Context, *db.Query) {
	if r.Connection != "" {
		ctx = db.Connection(ctx, r.Connection)
	}
	table := r.Table
	if table == "" {
		table = "settings"
	}

	return ctx, db.Table(table)
}

// PropertiesInGroup implements Repository.
func (r *DatabaseRepository) PropertiesInGroup(ctx context.Context, group string) (map[string]json.RawMessage, error) {
	ctx, q := r.query(ctx)
	rows, err := q.Select("name", "payload").WhereEq("group", group).Get[settingRow](ctx)
	if err != nil {
		return nil, err
	}
	properties := make(map[string]json.RawMessage, len(rows))
	for _, row := range rows {
		properties[row.Name] = row.Payload.V
	}

	return properties, nil
}

// PropertyExists implements Repository.
func (r *DatabaseRepository) PropertyExists(ctx context.Context, group, name string) (bool, error) {
	ctx, q := r.query(ctx)

	return q.WhereEq("group", group).WhereEq("name", name).Exists(ctx)
}

// PropertyPayload implements Repository.
func (r *DatabaseRepository) PropertyPayload(ctx context.Context, group, name string) (json.RawMessage, error) {
	ctx, q := r.query(ctx)
	row, err := q.Select("name", "payload").WhereEq("group", group).WhereEq("name", name).First[settingRow](ctx)
	if err != nil {
		return nil, err
	}

	return row.Payload.V, nil
}

// CreateProperty implements Repository.
func (r *DatabaseRepository) CreateProperty(ctx context.Context, group, name string, payload json.RawMessage, locked bool) error {
	ctx, q := r.query(ctx)
	now := time.Now()

	return q.Insert(ctx, db.Values{
		"group":      group,
		"name":       name,
		"payload":    db.NewJSON(payload),
		"locked":     locked,
		"created_at": now,
		"updated_at": now,
	})
}

// UpdatePropertiesPayload implements Repository.
func (r *DatabaseRepository) UpdatePropertiesPayload(ctx context.Context, group string, properties map[string]json.RawMessage) error {
	if len(properties) == 0 {
		return nil
	}
	ctx, q := r.query(ctx)
	now := time.Now()
	rows := make([]db.Values, 0, len(properties))
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		rows = append(rows, db.Values{
			"group":      group,
			"name":       name,
			"payload":    db.NewJSON(properties[name]),
			"locked":     false,
			"created_at": now,
			"updated_at": now,
		})
	}
	_, err := q.Upsert(ctx, rows, []string{"group", "name"}, []string{"payload", "updated_at"})

	return err
}

// DeleteProperty implements Repository.
func (r *DatabaseRepository) DeleteProperty(ctx context.Context, group, name string) error {
	ctx, q := r.query(ctx)
	_, err := q.WhereEq("group", group).WhereEq("name", name).Delete(ctx)

	return err
}

// LockProperties implements Repository.
func (r *DatabaseRepository) LockProperties(ctx context.Context, group string, names []string) error {
	return r.setLocked(ctx, group, names, true)
}

// UnlockProperties implements Repository.
func (r *DatabaseRepository) UnlockProperties(ctx context.Context, group string, names []string) error {
	return r.setLocked(ctx, group, names, false)
}

func (r *DatabaseRepository) setLocked(ctx context.Context, group string, names []string, locked bool) error {
	if len(names) == 0 {
		return nil
	}
	ctx, q := r.query(ctx)
	_, err := q.WhereEq("group", group).WhereIn("name", names).Update(ctx, db.Values{"locked": locked, "updated_at": time.Now()})

	return err
}

// LockedProperties implements Repository.
func (r *DatabaseRepository) LockedProperties(ctx context.Context, group string) ([]string, error) {
	ctx, q := r.query(ctx)

	return q.WhereEq("group", group).WhereEq("locked", true).OrderBy("name").Pluck[string](ctx, "name")
}

// RedisRepository stores each group's properties in a Redis hash named for
// the group, and its locked properties in a set named locks.{group}, as
// spatie/laravel-settings does.
type RedisRepository struct {
	// Connection names the Redis connection, or the default one when empty.
	Connection string
	// Prefix, when set, starts every key, followed by a dot.
	Prefix string
}

func (r *RedisRepository) client(ctx context.Context) redis.Client {
	if r.Connection == "" {
		return redis.From(ctx)
	}

	return redis.Connection(ctx, r.Connection)
}

func (r *RedisRepository) key(name string) string {
	if r.Prefix == "" {
		return name
	}

	return r.Prefix + "." + name
}

func (r *RedisRepository) locksKey(group string) string {
	return r.key("locks." + group)
}

// PropertiesInGroup implements Repository.
func (r *RedisRepository) PropertiesInGroup(ctx context.Context, group string) (map[string]json.RawMessage, error) {
	values, err := r.client(ctx).HGetAll(ctx, r.key(group)).Result()
	if err != nil {
		return nil, err
	}
	properties := make(map[string]json.RawMessage, len(values))
	for name, payload := range values {
		properties[name] = json.RawMessage(payload)
	}

	return properties, nil
}

// PropertyExists implements Repository.
func (r *RedisRepository) PropertyExists(ctx context.Context, group, name string) (bool, error) {
	return r.client(ctx).HExists(ctx, r.key(group), name).Result()
}

// PropertyPayload implements Repository.
func (r *RedisRepository) PropertyPayload(ctx context.Context, group, name string) (json.RawMessage, error) {
	payload, err := r.client(ctx).HGet(ctx, r.key(group), name).Result()
	if err != nil {
		return nil, err
	}

	return json.RawMessage(payload), nil
}

// CreateProperty implements Repository.
func (r *RedisRepository) CreateProperty(ctx context.Context, group, name string, payload json.RawMessage, locked bool) error {
	if err := r.client(ctx).HSet(ctx, r.key(group), name, string(payload)).Err(); err != nil {
		return err
	}
	if locked {
		return r.LockProperties(ctx, group, []string{name})
	}

	return nil
}

// UpdatePropertiesPayload implements Repository.
func (r *RedisRepository) UpdatePropertiesPayload(ctx context.Context, group string, properties map[string]json.RawMessage) error {
	if len(properties) == 0 {
		return nil
	}
	values := make(map[string]any, len(properties))
	for name, payload := range properties {
		values[name] = string(payload)
	}

	return r.client(ctx).HSet(ctx, r.key(group), values).Err()
}

// DeleteProperty implements Repository.
func (r *RedisRepository) DeleteProperty(ctx context.Context, group, name string) error {
	client := r.client(ctx)
	if err := client.HDel(ctx, r.key(group), name).Err(); err != nil {
		return err
	}

	return client.SRem(ctx, r.locksKey(group), name).Err()
}

// LockProperties implements Repository.
func (r *RedisRepository) LockProperties(ctx context.Context, group string, names []string) error {
	if len(names) == 0 {
		return nil
	}

	return r.client(ctx).SAdd(ctx, r.locksKey(group), toAny(names)...).Err()
}

// UnlockProperties implements Repository.
func (r *RedisRepository) UnlockProperties(ctx context.Context, group string, names []string) error {
	if len(names) == 0 {
		return nil
	}

	return r.client(ctx).SRem(ctx, r.locksKey(group), toAny(names)...).Err()
}

// LockedProperties implements Repository.
func (r *RedisRepository) LockedProperties(ctx context.Context, group string) ([]string, error) {
	names, err := r.client(ctx).SMembers(ctx, r.locksKey(group)).Result()
	slices.Sort(names)

	return names, err
}

func toAny(names []string) []any {
	values := make([]any, len(names))
	for i, name := range names {
		values[i] = name
	}

	return values
}

var (
	_ Repository = (*DatabaseRepository)(nil)
	_ Repository = (*RedisRepository)(nil)
)
