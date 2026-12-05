package settings_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

const simpleKey = "settings.github.com/reusserdesign/laravel-go-settings_test.SimpleSettings"

func cached(with ...laraveltest.Option) []laraveltest.Option {
	return append([]laraveltest.Option{laraveltest.Env(map[string]string{"SETTINGS_CACHE_ENABLED": "true"})}, with...)
}

// changeBehindTheCache changes the stored name without the package knowing.
func changeBehindTheCache(t testing.TB, ctx context.Context, name string) {
	t.Helper()
	err := (&settings.DatabaseRepository{}).UpdatePropertiesPayload(ctx, "dummy_simple", map[string]json.RawMessage{
		"name": must[[]byte](t)(json.Marshal(name)),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCachedSettingsDontReadTheRepository(t *testing.T) {
	events := &recorder{}
	client := newApp(t, cached(listening(laravel.Listen(func(_ context.Context, e settings.SettingsLoaded) error {
		events.record(e)
		return nil
	})))...)
	ctx := client.Context()
	migrateSimple(t, ctx)

	must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	changeBehindTheCache(t, ctx, "Changed")
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	if s.Name != "Louis Armstrong" {
		t.Errorf("name = %q, want the cached one", s.Name)
	}
	got := events.all()
	if len(got) != 2 || got[0].(settings.SettingsLoaded).LoadedFromCache || !got[1].(settings.SettingsLoaded).LoadedFromCache {
		t.Errorf("loaded events = %#v", got)
	}
	if found := must[bool](t)(cache.Has(ctx, simpleKey)); !found {
		t.Errorf("nothing is cached under %s", simpleKey)
	}
}

func TestSavingRefreshesTheCache(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	s.Name = "Saved"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	changeBehindTheCache(t, ctx, "Changed")

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Saved" {
		t.Errorf("name = %q, want the saved one from the cache", s.Name)
	}
}

func TestClearingTheCache(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrateSimple(t, ctx)
	must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	changeBehindTheCache(t, ctx, "Changed")

	client.Command("settings:clear-cache").AssertSuccessful().AssertErrorOutputContains("Cached settings cleared!")

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Changed" {
		t.Errorf("name = %q after clearing the cache", s.Name)
	}
}

func TestACachedEntryWithoutACurrentPropertyIsReplaced(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrateSimple(t, ctx)
	// An entry from before description was added.
	must[struct{}](t)(struct{}{}, cache.Put(ctx, simpleKey, map[string]any{"properties": map[string]any{"name": `"Old"`}}, time.Hour))

	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	if s.Name != "Louis Armstrong" || s.Description != "Hello Dolly" {
		t.Errorf("loaded %+v, want the repository's", s)
	}
	entry, _, _ := cache.Get[map[string]map[string]any](ctx, simpleKey)
	if entry["properties"]["description"] != "Hello Dolly" {
		t.Errorf("the cache holds %v, want it replaced", entry)
	}
}

func TestAnUnreadableCacheEntryLoadsFromTheRepository(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrateSimple(t, ctx)
	must[struct{}](t)(struct{}{}, cache.Put(ctx, simpleKey, "not settings", time.Hour))

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Louis Armstrong" {
		t.Errorf("name = %q", s.Name)
	}
}

func TestEncryptedPropertiesStayEncryptedInTheCache(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrate(t, ctx, "dummy_encrypted", func(b *settings.Blueprint) {
		b.AddEncrypted("secret", "hunter2")
		b.AddEncrypted("numbers", []int{1})
		b.Add("nothing", nil)
		b.Add("plain", "visible")
		b.Add("tags", nil)
	})

	must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx))

	raw, found, err := cache.Get[json.RawMessage](ctx, "settings.github.com/reusserdesign/laravel-go-settings_test.EncryptedSettings")
	if err != nil || !found {
		t.Fatalf("nothing cached: %v", err)
	}
	if strings.Contains(string(raw), "hunter2") || !strings.Contains(string(raw), "visible") {
		t.Errorf("the cache holds %s", raw)
	}
	if s := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx)); s.Secret != "hunter2" {
		t.Errorf("secret from the cache = %q", s.Secret)
	}
}

func TestComplexTypesWithCastsAreCached(t *testing.T) {
	client := newApp(t, cached()...)
	ctx := client.Context()
	migrate(t, ctx, "dummy_cast", func(b *settings.Blueprint) {
		b.Add("price", Money{Cents: 1250, Currency: "EUR"})
	})

	must[*CastSettings](t)(settings.Get[CastSettings](ctx))
	// CacheKey names the entry.
	if found := must[bool](t)(cache.Has(ctx, "settings.cast-settings")); !found {
		t.Fatal("nothing is cached under the class's cache key")
	}
	if s := must[*CastSettings](t)(settings.Get[CastSettings](ctx)); s.Price != (Money{Cents: 1250, Currency: "EUR"}) {
		t.Errorf("price from the cache = %+v", s.Price)
	}
}

func TestARepositoryCanHaveACacheOfItsOwn(t *testing.T) {
	client := newAppWith(t, func(cfg *settings.Config) {
		cfg.RepositoryCaches = map[string]settings.CacheConfig{"redis": {Enabled: true, Prefix: "redis-settings"}}
	})
	ctx := client.Context()
	migrateSimple(t, ctx)
	if err := (settings.Migrator{Repository: "redis"}).Add(ctx, "dummy_redis.name", "Redis"); err != nil {
		t.Fatal(err)
	}

	must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	must[*RedisSettings](t)(settings.Get[RedisSettings](ctx))

	if found := must[bool](t)(cache.Has(ctx, simpleKey)); found {
		t.Error("the default cache is off, but SimpleSettings were cached")
	}
	if found := must[bool](t)(cache.Has(ctx, "redis-settings.settings.github.com/reusserdesign/laravel-go-settings_test.RedisSettings")); !found {
		t.Error("RedisSettings weren't cached in the redis repository's cache")
	}

	client.Command("settings:clear-cache").AssertSuccessful()
	if found := must[bool](t)(cache.Has(ctx, "redis-settings.settings.github.com/reusserdesign/laravel-go-settings_test.RedisSettings")); found {
		t.Error("clearing left the redis repository's cache")
	}
}

type tenantKey struct{}

func TestTheResolvedPrefixNamesTheCacheEntry(t *testing.T) {
	client := newAppWith(t, func(cfg *settings.Config) {
		cfg.Cache.Prefix = "app"
		cfg.CachePrefix = func(ctx context.Context) string {
			tenant, _ := ctx.Value(tenantKey{}).(string)
			return tenant
		}
	}, cached()...)
	ctx := client.Context()
	migrateSimple(t, ctx)

	must[*SimpleSettings](t)(settings.Get[SimpleSettings](context.WithValue(ctx, tenantKey{}, "acme")))
	must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	for _, key := range []string{"app.acme." + simpleKey, "app." + simpleKey} {
		if found := must[bool](t)(cache.Has(ctx, key)); !found {
			t.Errorf("nothing is cached under %s", key)
		}
	}
}

func TestMemoizedCachedSettings(t *testing.T) {
	client := newApp(t, cached(laraveltest.Env(map[string]string{"SETTINGS_CACHE_MEMO": "true", "SETTINGS_CACHE_TTL": "60"}))...)
	ctx := client.Context()
	migrateSimple(t, ctx)

	must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	changeBehindTheCache(t, ctx, "Changed")
	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Louis Armstrong" {
		t.Errorf("name = %q, want the cached one", s.Name)
	}
	if cfg := settings.From(ctx).Config().Cache; !cfg.Memo || cfg.TTL.Seconds() != 60 {
		t.Errorf("cache config = %+v", cfg)
	}
}
