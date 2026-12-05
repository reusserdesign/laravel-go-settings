package settings

import (
	"context"
	"path/filepath"
	"reflect"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
)

// Config is the package's settings, after config/settings.php. Register reads
// them from the environment, then hands them to each function given to
// [New]:
//
//	settings.New(func(cfg *settings.Config) {
//		cfg.Settings = appsettings.All
//		cfg.Migrations = settingsmigrations.All
//	})
type Config struct {
	// Settings are the application's settings classes, as values such as
	// GeneralSettings{}. settings:clear-cache clears their cache entries, and
	// settings migrations cast their properties. settings:discover writes the
	// list for the settings classes in Path.
	Settings []Settings

	// Migrations are the application's settings migrations, which migrate
	// runs with its other migrations and records in the migrations table.
	// make:settings-migration writes each one and adds it to the All list in
	// MigrationsPath.
	Migrations []db.Migration

	// Path is the directory, relative to the application's base path, where
	// make:setting writes settings classes and settings:discover looks for
	// them. SETTINGS_PATH sets it: settings unless set.
	Path string

	// MigrationsPath is the directory, relative to the application's base
	// path, where make:settings-migration writes settings migrations.
	// SETTINGS_MIGRATIONS_PATH sets it: database/settings unless set.
	MigrationsPath string

	// DefaultRepository names the repository for settings classes that don't
	// name one. SETTINGS_DEFAULT_REPOSITORY sets it: database unless set.
	DefaultRepository string

	// Repositories are the places settings are stored, by name: database and
	// redis unless changed. Add a Repository of your own to store them
	// elsewhere.
	Repositories map[string]Repository

	// Cache caches loaded settings, for every repository without a cache of
	// its own in RepositoryCaches.
	Cache CacheConfig

	// RepositoryCaches cache the settings of the repositories they name
	// differently from Cache.
	RepositoryCaches map[string]CacheConfig

	// CachePrefix, when set, returns a prefix for cache keys added after
	// Cache.Prefix, such as the current tenant, after
	// SettingsCache::resolvePrefixUsing. An empty prefix adds nothing.
	CachePrefix func(ctx context.Context) string

	// Casts convert properties of a type between their fields and the
	// repository, for every settings class, after global_casts. They start
	// with the casts for time.Time, *time.Time, time.Duration and
	// *time.Location.
	Casts map[reflect.Type]Cast
}

// CacheConfig is how settings are cached.
type CacheConfig struct {
	// Enabled caches settings. SETTINGS_CACHE_ENABLED sets it: off unless set.
	Enabled bool
	// Store names the cache store, or the default store when empty.
	// SETTINGS_CACHE_STORE sets it.
	Store string
	// Prefix starts each cache key. SETTINGS_CACHE_PREFIX sets it.
	Prefix string
	// TTL is how long settings stay cached, or until they're saved or
	// cleared when zero. SETTINGS_CACHE_TTL sets it in seconds.
	TTL time.Duration
	// Memo keeps settings read from the cache in memory for the rest of the
	// request or job. SETTINGS_CACHE_MEMO sets it.
	Memo bool
}

// DefaultCasts returns the casts that Config.Casts starts with.
func DefaultCasts() map[reflect.Type]Cast {
	return map[reflect.Type]Cast{
		reflect.TypeFor[time.Time]():      TimeCast{},
		reflect.TypeFor[*time.Time]():     TimeCast{},
		reflect.TypeFor[time.Duration]():  DurationCast{},
		reflect.TypeFor[*time.Location](): LocationCast{},
	}
}

func configFromEnv(env *config.Env) Config {
	return Config{
		Path:              filepath.FromSlash(env.String("SETTINGS_PATH", "settings")),
		MigrationsPath:    filepath.FromSlash(env.String("SETTINGS_MIGRATIONS_PATH", "database/settings")),
		DefaultRepository: env.String("SETTINGS_DEFAULT_REPOSITORY", "database"),
		Repositories: map[string]Repository{
			"database": &DatabaseRepository{
				Table:      env.String("SETTINGS_DATABASE_TABLE", "settings"),
				Connection: env.String("SETTINGS_DATABASE_CONNECTION", ""),
			},
			"redis": &RedisRepository{
				Connection: env.String("SETTINGS_REDIS_CONNECTION", ""),
				Prefix:     env.String("SETTINGS_REDIS_PREFIX", ""),
			},
		},
		Cache: CacheConfig{
			Enabled: env.Bool("SETTINGS_CACHE_ENABLED", false),
			Store:   env.String("SETTINGS_CACHE_STORE", ""),
			Prefix:  env.String("SETTINGS_CACHE_PREFIX", ""),
			TTL:     time.Duration(max(env.Int("SETTINGS_CACHE_TTL", 0), 0)) * time.Second,
			Memo:    env.Bool("SETTINGS_CACHE_MEMO", false),
		},
		Casts: DefaultCasts(),
	}
}
