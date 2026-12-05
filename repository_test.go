package settings_test

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

// exerciseRepository runs every Repository method against repository.
func exerciseRepository(t *testing.T, ctx context.Context, repository settings.Repository) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	check(repository.CreateProperty(ctx, "test", "a", json.RawMessage(`"Alpha"`), false))
	check(repository.CreateProperty(ctx, "test", "b", json.RawMessage(`[1,2]`), true))
	check(repository.CreateProperty(ctx, "other", "a", json.RawMessage(`true`), false))

	properties := must[map[string]json.RawMessage](t)(repository.PropertiesInGroup(ctx, "test"))
	if !slices.Equal(slices.Sorted(maps.Keys(properties)), []string{"a", "b"}) || compact(t, properties["a"]) != `"Alpha"` || compact(t, properties["b"]) != `[1,2]` {
		t.Errorf("properties = %s", properties)
	}
	if exists := must[bool](t)(repository.PropertyExists(ctx, "test", "a")); !exists {
		t.Error("test.a doesn't exist")
	}
	if exists := must[bool](t)(repository.PropertyExists(ctx, "test", "c")); exists {
		t.Error("test.c exists")
	}
	if payload := must[json.RawMessage](t)(repository.PropertyPayload(ctx, "other", "a")); compact(t, payload) != "true" {
		t.Errorf("other.a = %s", payload)
	}

	check(repository.UpdatePropertiesPayload(ctx, "test", map[string]json.RawMessage{"a": json.RawMessage(`"Beta"`), "c": json.RawMessage(`null`)}))
	properties = must[map[string]json.RawMessage](t)(repository.PropertiesInGroup(ctx, "test"))
	if compact(t, properties["a"]) != `"Beta"` || compact(t, properties["c"]) != "null" || len(properties) != 3 {
		t.Errorf("after updating: %s", properties)
	}

	if locked := must[[]string](t)(repository.LockedProperties(ctx, "test")); !slices.Equal(locked, []string{"b"}) {
		t.Errorf("locked = %v", locked)
	}
	check(repository.LockProperties(ctx, "test", []string{"a", "c"}))
	check(repository.UnlockProperties(ctx, "test", []string{"b"}))
	if locked := must[[]string](t)(repository.LockedProperties(ctx, "test")); !slices.Equal(locked, []string{"a", "c"}) {
		t.Errorf("locked after changing = %v", locked)
	}
	if locked := must[[]string](t)(repository.LockedProperties(ctx, "other")); len(locked) != 0 {
		t.Errorf("other's locked = %v", locked)
	}

	check(repository.DeleteProperty(ctx, "test", "a"))
	if exists := must[bool](t)(repository.PropertyExists(ctx, "test", "a")); exists {
		t.Error("test.a still exists")
	}
	if locked := must[[]string](t)(repository.LockedProperties(ctx, "test")); !slices.Equal(locked, []string{"c"}) {
		t.Errorf("locked after deleting = %v", locked)
	}
	check(repository.UpdatePropertiesPayload(ctx, "test", nil))
	check(repository.LockProperties(ctx, "test", nil))
}

func TestTheDatabaseRepository(t *testing.T) {
	client := newApp(t)

	exerciseRepository(t, client.Context(), &settings.DatabaseRepository{})
}

func TestTheRedisRepository(t *testing.T) {
	server := newRedis(t)
	client := newApp(t, laraveltest.Env(map[string]string{"REDIS_URL": "redis://" + server.Addr()}))
	ctx := client.Context()

	exerciseRepository(t, ctx, &settings.RedisRepository{Prefix: "app"})

	// The keys are those spatie/laravel-settings uses.
	if got := must[[]string](t)(server.HKeys("app.test")); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("the app.test hash holds %v", got)
	}
	if got := must[[]string](t)(server.Members("app.locks.test")); !slices.Equal(got, []string{"c"}) {
		t.Errorf("the app.locks.test set holds %v", got)
	}
	if got := server.HGet("app.other", "a"); got != "true" {
		t.Errorf("app.other a = %q", got)
	}
}

func TestTheRedisRepositoryWithoutAPrefixOnANamedConnection(t *testing.T) {
	server := newRedis(t)
	client := newApp(t, laraveltest.Env(map[string]string{"REDIS_URL": "redis://" + server.Addr()}))
	ctx := client.Context()
	repository := &settings.RedisRepository{Connection: "cache"}

	if err := repository.CreateProperty(ctx, "test", "a", json.RawMessage(`1`), true); err != nil {
		t.Fatal(err)
	}

	// The cache connection selects database 1.
	server.Select(1)
	if got := server.HGet("test", "a"); got != "1" {
		t.Errorf("test a = %q in database 1", got)
	}
	if got := must[[]string](t)(server.Members("locks.test")); !slices.Equal(got, []string{"a"}) {
		t.Errorf("locks.test = %v", got)
	}
}

func TestSettingsInRedis(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	m := settings.Migrator{Repository: "redis"}
	if err := m.Add(ctx, "dummy_redis.name", "Redis"); err != nil {
		t.Fatal(err)
	}

	s := must[*RedisSettings](t)(settings.Get[RedisSettings](ctx))
	if err := settings.Lock[RedisSettings](ctx, "name"); err != nil {
		t.Fatal(err)
	}
	s.Name = "Changed"
	if err := settings.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if s.Name != "Redis" {
		t.Errorf("the locked name = %q", s.Name)
	}
	if err := settings.Unlock[RedisSettings](ctx, "name"); err != nil {
		t.Fatal(err)
	}
	s.Name = "Changed"
	if err := settings.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if again := must[*RedisSettings](t)(settings.Get[RedisSettings](ctx)); again.Name != "Changed" {
		t.Errorf("name = %q", again.Name)
	}
}

func TestADefaultRepositoryOfTheApplicationsOwn(t *testing.T) {
	memory := &memoryRepository{groups: map[string]map[string]json.RawMessage{}}
	client := newAppWith(t, func(cfg *settings.Config) {
		cfg.Repositories["memory"] = memory
		cfg.DefaultRepository = "memory"
	})
	ctx := client.Context()

	migrateSimple(t, ctx)

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Louis Armstrong" {
		t.Errorf("name = %q", s.Name)
	}
	if len(memory.groups["dummy_simple"]) != 2 {
		t.Errorf("the memory repository holds %v", memory.groups)
	}
}

// memoryRepository keeps settings in a map, as a repository of an
// application's own might keep them elsewhere.
type memoryRepository struct {
	groups map[string]map[string]json.RawMessage
}

func (r *memoryRepository) PropertiesInGroup(_ context.Context, group string) (map[string]json.RawMessage, error) {
	return maps.Clone(r.groups[group]), nil
}

func (r *memoryRepository) PropertyExists(_ context.Context, group, name string) (bool, error) {
	_, ok := r.groups[group][name]
	return ok, nil
}

func (r *memoryRepository) PropertyPayload(_ context.Context, group, name string) (json.RawMessage, error) {
	return r.groups[group][name], nil
}

func (r *memoryRepository) CreateProperty(ctx context.Context, group, name string, payload json.RawMessage, _ bool) error {
	return r.UpdatePropertiesPayload(ctx, group, map[string]json.RawMessage{name: payload})
}

func (r *memoryRepository) UpdatePropertiesPayload(_ context.Context, group string, properties map[string]json.RawMessage) error {
	if r.groups[group] == nil {
		r.groups[group] = map[string]json.RawMessage{}
	}
	maps.Copy(r.groups[group], properties)
	return nil
}

func (r *memoryRepository) DeleteProperty(_ context.Context, group, name string) error {
	delete(r.groups[group], name)
	return nil
}

func (r *memoryRepository) LockProperties(context.Context, string, []string) error   { return nil }
func (r *memoryRepository) UnlockProperties(context.Context, string, []string) error { return nil }
func (r *memoryRepository) LockedProperties(context.Context, string) ([]string, error) {
	return nil, nil
}
