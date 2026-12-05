# Settings for Laravel for Go

Strongly typed application settings for [Laravel for Go](https://go.laravel.com), after [spatie/laravel-settings](https://github.com/spatie/laravel-settings): settings classes as Go structs, stored in the database or Redis, changed by settings migrations, with encrypted and locked properties, casts, caching, events and fakes.

The database repository uses the PHP package's `settings` table (`group`, `name`, `locked`, `payload` JSON), its migration name, and the PHP package's payload and encryption formats, so a PHP and a Go application can share their settings.

## Install

```shell
go get github.com/reusserdesign/laravel-go-settings
```

A settings class is a struct with a `Group` method on its value. Its exported fields are its properties, named by their `json` tags (or else the field name in snake case):

```go
// settings/general_settings.go
package settings

type GeneralSettings struct {
	SiteName   string        `json:"site_name"`
	SiteActive bool          `json:"site_active"`
	APIKey     string        `json:"api_key" settings:"encrypted"`
	LaunchAt   time.Time     `json:"launch_at"`
	Timeout    time.Duration `json:"timeout"`
}

func (GeneralSettings) Group() string { return "general" }
```

`laravel make:setting GeneralSettings --group=general -m` writes the class, lists it in `settings/discovered.go`, and starts its migration. In `bootstrap/app.go`, install the package with the classes and the settings migrations:

```go
import (
	settingsmigrations "app/database/settings"
	appsettings "app/settings"

	laravelsettings "github.com/reusserdesign/laravel-go-settings"
)

Packages: []laravel.Package{
	laravelsettings.New(func(cfg *laravelsettings.Config) {
		cfg.Settings = appsettings.All
		cfg.Migrations = settingsmigrations.All
	}),
},
```

Then run `laravel migrate`, which creates the `settings` table and runs the settings migrations with the application's own, recording them in the `migrations` table.

## Using settings

```go
general, err := settings.Get[appsettings.GeneralSettings](r)
if err != nil {
	return web.Fail(err)
}

general.SiteName = "Laravel"
err = settings.Save(r, general)
```

| PHP | Go |
| --- | --- |
| `app(GeneralSettings::class)` | `settings.Get[GeneralSettings](ctx)` |
| `$settings->save()` | `settings.Save(ctx, s)` |
| `$settings->fill([...])` | `settings.Fill(s, map[string]any{...})` |
| `$settings->refresh()` | `settings.Refresh(ctx, s)` |
| `$settings->lock('name')`, `unlock` | `settings.Lock[T](ctx, "name")`, `settings.Unlock[T]` |
| `isLocked`, `isUnlocked`, `getLockedProperties` | `settings.IsLocked[T]`, `settings.IsUnlocked[T]`, `settings.LockedProperties[T]` |
| `GeneralSettings::fake([...])` | `settingstest.Fake[T](t, client, map[string]any{...})` |

Loading fails with a `*settings.MissingSettingsError` when the repository lacks a property, unless the class has a default for it. Saving locked properties keeps the repository's values and copies them back into the struct. Saving fails when the repository lacks a property, such as one that loaded from a default: migrate it first.

A class may also implement:

| Method | PHP counterpart |
| --- | --- |
| `Repository() string` | `repository()` |
| `Casts() map[string]settings.Cast` | `casts()` |
| `Encrypted() []string` (or the field tag `settings:"encrypted"`) | `encrypted()`, `#[ShouldBeEncrypted]` |
| `CacheKey() string` | `cacheKey()` |
| `Defaults() map[string]any` | property default values |

## Settings migrations

`laravel make:settings-migration create_general_settings` writes a migration to `database/settings` and adds it to the `All` list in `database/settings/migrations.go`:

```go
func createGeneralSettings(ctx context.Context) error {
	var migrator laravelsettings.Migrator

	return migrator.InGroup(ctx, "general", func(group *laravelsettings.Blueprint) {
		group.Add("site_name", "Spatie")
		group.Add("site_active", true)
		group.AddEncrypted("api_key", "")
		group.Add("launch_at", time.Now())
		group.Add("timeout", 30*time.Second)
	})
}
```

The `Migrator` takes properties as `group.name`: `Add`, `AddEncrypted`, `Rename`, `Update`, `UpdateEncrypted`, `Delete`, `DeleteIfExists`, `Encrypt`, `Decrypt`, `Exists` and `InGroup`. `Update` is generic, so the stored value is decoded into the type the function takes:

```go
err := migrator.Update(ctx, "general.timeout", func(d time.Duration) time.Duration { return 2 * d })
```

`settings.Migrator{Repository: "redis"}` changes another repository. A `Blueprint` keeps the first error, skips the changes after it, and `InGroup` returns it. Migrations run in the transaction that records them, so a failed one rolls back its database changes.

## Casts

Properties use `encoding/json` unless a cast applies, so a type of your own may implement `json.Marshaler` and `json.Unmarshaler`. The global casts store:

| Type | Stored as | PHP cast |
| --- | --- | --- |
| `time.Time`, `*time.Time` | DATE_ATOM string, `"2026-12-04T10:00:00+01:00"` | `DateTimeInterfaceCast` |
| `*time.Location` | its name, `"Europe/Brussels"` | `DateTimeZoneCast` |
| `time.Duration` | Go duration string, `"1h30m0s"`; numbers read as seconds | none |

A cast of your own implements `settings.Cast`, or comes from `settings.CastFunc`:

```go
var moneyCast = settings.CastFunc(
	func(payload json.RawMessage) (Money, error) { /* ... */ },
	func(m Money) (any, error) { return m.String(), nil },
)

func (BillingSettings) Casts() map[string]settings.Cast {
	return map[string]settings.Cast{"price": moneyCast}
}
```

Register one for every class with `cfg.Casts[reflect.TypeFor[Money]()] = moneyCast`, as `global_casts` does.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `SETTINGS_DEFAULT_REPOSITORY` | `database` | `database`, `redis`, or a repository added in code |
| `SETTINGS_DATABASE_TABLE` | `settings` | |
| `SETTINGS_DATABASE_CONNECTION` | the default connection | |
| `SETTINGS_REDIS_CONNECTION` | the default connection | |
| `SETTINGS_REDIS_PREFIX` | none | Starts each key, followed by a dot |
| `SETTINGS_CACHE_ENABLED` | `false` | |
| `SETTINGS_CACHE_STORE` | the default store | |
| `SETTINGS_CACHE_PREFIX` | none | |
| `SETTINGS_CACHE_TTL` | until saved or cleared | Seconds |
| `SETTINGS_CACHE_MEMO` | `false` | Keeps cached settings in memory for the request or job |
| `SETTINGS_PATH` | `settings` | Where `make:setting` and `settings:discover` work |
| `SETTINGS_MIGRATIONS_PATH` | `database/settings` | Where `make:settings-migration` writes |

Change anything else in code: a repository of your own (`cfg.Repositories["vault"] = myRepository`), a cache for one repository (`cfg.RepositoryCaches["redis"] = settings.CacheConfig{...}`), or a dynamic cache key prefix, such as the tenant, as `SettingsCache::resolvePrefixUsing` does:

```go
cfg.CachePrefix = func(ctx context.Context) string { return tenant.From(ctx).Slug }
```

Encrypted properties use `APP_KEY`, reading with `APP_PREVIOUS_KEYS` too.

## Commands

| Command | |
| --- | --- |
| `settings:clear-cache` | Forgets the cached settings of every class in `Config.Settings` |
| `settings:discover` | Lists the classes in `SETTINGS_PATH` in that package's `All`, in `discovered.go` |
| `make:setting NAME [--group=default] [--path=] [-m]` | Writes a settings class, `make:settings` too |
| `make:settings-migration NAME [PATH]` | Writes a settings migration |

## Events

`settings.LoadingSettings` (its `Properties` payloads may be changed), `settings.SettingsLoaded` (with `LoadedFromCache`), `settings.SavingSettings` (change the struct `Settings` points to; `OriginalValues` holds the stored settings) and `settings.SettingsSaved`. Listen with `laravel.Listen`.

## Testing

```go
func TestTheHomePageShowsTheSiteName(t *testing.T) {
	client := tests.New(t)
	settingstest.Fake[appsettings.GeneralSettings](t, client, map[string]any{"site_name": "Laravel"})

	client.Get("/").AssertOK().AssertSee("Laravel")
}
```

`Fake` reads the properties it isn't given from the repository, `FakeOnly` fails the test instead, and `Use` fakes a whole struct. Saving a faked class stores it and updates the fake.

The package's tests run on SQLite, and on PostgreSQL or MySQL when `SETTINGS_TEST_DATABASE_URL` names a database kept for them, which they wipe. Redis runs in-process.

```shell
go test -race ./...
```

## Differences from spatie/laravel-settings

- Settings classes are structs, so loading and saving go through `settings.Get`, `settings.Save` and the other functions rather than methods on the class, and the Go type's package path and name stand in for its PHP class name.
- Go can't find types at run time, so `settings:discover` writes the list as source code instead of caching it, and there's no `settings:clear-discovered`.
- Defaults come from a `Defaults` method, since Go fields have no default values.
- Values are always JSON: there are no `encoder` and `decoder` settings.
- The cache holds the stored payloads, with encrypted properties still encrypted, rather than a serialized PHP object, so PHP and Go applications don't share cache entries.
- Encrypted values are PHP-serialized before encryption, as Laravel's `encrypt` does, for JSON-shaped values (no PHP objects).
- Settings migrations aren't run again after a schema dump is loaded: Laravel for Go has no `SchemaLoaded` event.
- The PHP package's default Redis config (`'prefix' => null`) starts keys with a dot; here no prefix means none.

## License

MIT. A port of [spatie/laravel-settings](https://github.com/spatie/laravel-settings), Copyright (c) Spatie bvba, also MIT.
