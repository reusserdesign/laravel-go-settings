// Package settings stores strongly typed application settings in a
// repository, such as the database or Redis, for Laravel for Go, after
// spatie/laravel-settings.
//
// A settings class is a struct with a Group method. Its exported fields are
// its properties, named by their json tags:
//
//	type GeneralSettings struct {
//		SiteName   string `json:"site_name"`
//		SiteActive bool   `json:"site_active"`
//	}
//
//	func (GeneralSettings) Group() string { return "general" }
//
// Settings migrations add the properties to the repository, and handlers,
// jobs, and commands read and save them through the context:
//
//	general, err := settings.Get[GeneralSettings](r)
//	general.SiteName = "Laravel"
//	err = settings.Save(r, general)
//
// Install the package in bootstrap/app.go with the application's settings
// classes and settings migrations:
//
//	Packages: []laravel.Package{settings.New(func(cfg *settings.Config) {
//		cfg.Settings = appsettings.All
//		cfg.Migrations = settingsmigrations.All
//	})},
package settings

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/crypt"

	"github.com/reusserdesign/laravel-go-settings/migrations"
)

// Settings is a settings class: a struct whose exported fields are stored in
// a repository under its group. Implement Group on the value, not the
// pointer, so the struct type itself satisfies Settings.
//
// A settings class may also implement:
//
//   - Repository() string, the name of the repository it's stored in, such
//     as redis, instead of the default repository.
//   - Casts() map[string]Cast, casts for some of its properties.
//   - Encrypted() []string, properties stored encrypted, besides fields
//     tagged settings:"encrypted".
//   - CacheKey() string, the key it's cached under, instead of its Go type's
//     name.
//   - Defaults() map[string]any, values for properties the repository
//     doesn't have yet.
//
// It's an alias, so a package of settings classes can list them as
// []interface{ Group() string } without importing this package.
type Settings = interface {
	Group() string
}

// Manager is the package, and the service that loads and saves settings.
// Install it with [New]; reach it with [From].
type Manager struct {
	configure []func(cfg *Config)
	config    Config

	classes   sync.Map // reflect.Type -> *class
	fakes     sync.Map // reflect.Type -> any (a *T)
	encrypter func() (*crypt.Encrypter, error)
}

// managerKey carries the Manager in the context of a settings migration,
// which may not carry the application's services.
type managerKey struct{}

// New returns the package. Each configure function changes the settings read
// from the environment.
func New(configure ...func(cfg *Config)) *Manager {
	return &Manager{configure: configure}
}

// From returns the Manager that ctx's application installed.
func From(ctx context.Context) *Manager {
	if m, ok := ctx.Value(managerKey{}).(*Manager); ok {
		return m
	}

	return laravel.ServicesOf[*Manager](ctx)
}

// Config returns the settings the package was installed with.
func (m *Manager) Config() *Config {
	return &m.config
}

// Register installs the package: its service, the settings table and the
// application's settings migrations, and the settings:clear-cache,
// settings:discover, make:setting and make:settings-migration commands.
func (m *Manager) Register(app *laravel.Registrar) error {
	cfg := configFromEnv(app.Env())
	for _, change := range m.configure {
		change(&cfg)
	}
	if _, ok := cfg.Repositories[cfg.DefaultRepository]; !ok {
		return fmt.Errorf("settings: the default repository %q isn't configured", cfg.DefaultRepository)
	}
	for _, s := range cfg.Settings {
		if s == nil {
			return fmt.Errorf("settings: Config.Settings holds a nil settings class")
		}
		if _, err := classOf(reflect.TypeOf(s), cfg.Casts); err != nil {
			return err
		}
	}
	m.config = cfg
	m.classes = sync.Map{}
	m.fakes = sync.Map{}
	appConfig := app.Config().App
	m.encrypter = sync.OnceValues(func() (*crypt.Encrypter, error) {
		return crypt.New(appConfig.Key, appConfig.Cipher, appConfig.PreviousKeys...)
	})

	app.Services(m)
	table := migrations.Table
	if repository, ok := cfg.Repositories["database"].(*DatabaseRepository); ok && repository.Table != "" {
		table = repository.Table
	}
	app.Migrations(migrations.For(table)...)
	// Settings migrations find the package through their context, since
	// the one the migrator gives them may not carry its services.
	for _, migration := range cfg.Migrations {
		run := migration.Run
		migration.Run = func(ctx context.Context) error {
			return run(context.WithValue(ctx, managerKey{}, m))
		}
		app.Migrations(migration)
	}
	app.Commands(
		&ClearCache{manager: m},
		&Discover{manager: m},
		&MakeSettings{manager: m},
		&MakeMigration{manager: m},
	)

	return nil
}

// repository returns the repository called name, or the default one when
// name is empty.
func (m *Manager) repository(name string) (Repository, error) {
	if name == "" {
		name = m.config.DefaultRepository
	}
	repository, ok := m.config.Repositories[name]
	if !ok {
		return nil, fmt.Errorf("settings: no repository named %q", name)
	}

	return repository, nil
}

// class returns what the package knows about settings type t.
func (m *Manager) class(t reflect.Type) (*class, error) {
	if c, ok := m.classes.Load(t); ok {
		return c.(*class), nil
	}
	c, err := classOf(t, m.config.Casts)
	if err != nil {
		return nil, err
	}
	actual, _ := m.classes.LoadOrStore(t, c)

	return actual.(*class), nil
}

// registered returns the classes of the registered settings, keyed by group.
func (m *Manager) registered() (map[string]*class, error) {
	classes := make(map[string]*class, len(m.config.Settings))
	for _, s := range m.config.Settings {
		c, err := m.class(reflect.TypeOf(s))
		if err != nil {
			return nil, err
		}
		classes[c.group] = c
	}

	return classes, nil
}

// Registered returns the application's settings classes, as Config.Settings
// lists them, without duplicates.
func (m *Manager) Registered() []Settings {
	var seen []reflect.Type
	var all []Settings
	for _, s := range m.config.Settings {
		if t := reflect.TypeOf(s); !slices.Contains(seen, t) {
			seen = append(seen, t)
			all = append(all, s)
		}
	}

	return all
}

var _ laravel.Package = (*Manager)(nil)
