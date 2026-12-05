package settings_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

// SimpleSettings has two plain properties, after the PHP package's
// DummySimpleSettings.
type SimpleSettings struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (SimpleSettings) Group() string { return "dummy_simple" }

// Data is a value stored as a JSON object, as a Data object is in PHP.
type Data struct {
	Name string `json:"name"`
}

// DummySettings has a property of every kind the package stores.
type DummySettings struct {
	String         string         `json:"string"`
	Bool           bool           `json:"bool"`
	Int            int            `json:"int"`
	Float          float64        `json:"float"`
	Array          []string       `json:"array"`
	NullableString *string        `json:"nullable_string"`
	DTO            Data           `json:"dto"`
	DTOArray       []Data         `json:"dto_array"`
	DateTime       time.Time      `json:"date_time"`
	NullableTime   *time.Time     `json:"nullable_time"`
	Zone           *time.Location `json:"zone"`
	Timeout        time.Duration  `json:"timeout"`
	Status         Status         `json:"status"`
}

func (DummySettings) Group() string { return "dummy" }

// Status is a string enum.
type Status string

// DefaultSettings has a default for its property, after the PHP package's
// DummySettingsWithDefaultValue.
type DefaultSettings struct {
	Site string `json:"site"`
}

func (DefaultSettings) Group() string { return "dummy_settings_with_default_value" }

func (DefaultSettings) Defaults() map[string]any { return map[string]any{"site": "spatie.be"} }

// EncryptedSettings stores two of its properties encrypted, one by its tag
// and one by its Encrypted method.
type EncryptedSettings struct {
	Secret  string   `json:"secret" settings:"encrypted"`
	Numbers []int    `json:"numbers"`
	Nothing *string  `json:"nothing" settings:"encrypted"`
	Plain   string   `json:"plain"`
	Tags    []string `json:"tags"`
}

func (EncryptedSettings) Group() string { return "dummy_encrypted" }

func (EncryptedSettings) Encrypted() []string { return []string{"numbers"} }

// RedisSettings live in the redis repository.
type RedisSettings struct {
	Name string `json:"name"`
}

func (RedisSettings) Group() string { return "dummy_redis" }

func (RedisSettings) Repository() string { return "redis" }

// Money is stored as a string such as "12.50 EUR" through a cast.
type Money struct {
	Cents    int64
	Currency string
}

// CastSettings cast one of their properties.
type CastSettings struct {
	Price Money `json:"price"`
}

func (CastSettings) Group() string { return "dummy_cast" }

func (CastSettings) Casts() map[string]settings.Cast {
	return map[string]settings.Cast{"price": moneyCast}
}

func (CastSettings) CacheKey() string { return "cast-settings" }

var moneyCast = settings.CastFunc(
	func(payload json.RawMessage) (Money, error) {
		var s string
		if err := json.Unmarshal(payload, &s); err != nil {
			return Money{}, err
		}
		var units, cents int64
		var currency string
		if _, err := fmt.Sscanf(s, "%d.%02d %s", &units, &cents, &currency); err != nil {
			return Money{}, err
		}
		return Money{Cents: units*100 + cents, Currency: currency}, nil
	},
	func(m Money) (any, error) {
		return fmt.Sprintf("%d.%02d %s", m.Cents/100, m.Cents%100, m.Currency), nil
	},
)

// newApp builds an application with the package and the test settings
// classes, on SQLite unless SETTINGS_TEST_DATABASE_URL names another
// database, which the tests wipe.
func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return newAppWith(t, nil, with...)
}

func newAppWith(t testing.TB, configure func(cfg *settings.Config), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	changes := []func(cfg *settings.Config){func(cfg *settings.Config) {
		cfg.Settings = []settings.Settings{
			SimpleSettings{}, DummySettings{}, DefaultSettings{}, EncryptedSettings{}, RedisSettings{}, CastSettings{},
		}
	}}
	if configure != nil {
		changes = append(changes, configure)
	}

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"DATABASE_URL": databaseURL(),
			"REDIS_URL":    "redis://" + newRedis(t).Addr(),
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
		Packages: []laravel.Package{settings.New(changes...)},
	}, with...)
}

// newRedis starts an in-process Redis server for the test.
func newRedis(t testing.TB) *miniredis.Miniredis {
	t.Helper()

	return miniredis.RunT(t)
}

// migrate runs define in group with the default repository, failing the
// test on an error.
func migrate(t testing.TB, ctx context.Context, group string, define func(b *settings.Blueprint)) {
	t.Helper()
	var migrator settings.Migrator
	if err := migrator.InGroup(ctx, group, define); err != nil {
		t.Fatal(err)
	}
}

func migrateSimple(t testing.TB, ctx context.Context) {
	t.Helper()
	migrate(t, ctx, "dummy_simple", func(b *settings.Blueprint) {
		b.Add("name", "Louis Armstrong")
		b.Add("description", "Hello Dolly")
	})
}

// storedPayload returns the payload the settings table holds for
// group.name.
func storedPayload(t testing.TB, ctx context.Context, group, name string) string {
	t.Helper()
	payload, err := (&settings.DatabaseRepository{}).PropertyPayload(ctx, group, name)
	if err != nil {
		t.Fatalf("reading %s.%s: %v", group, name, err)
	}

	return compact(t, payload)
}

// compact returns payload without insignificant whitespace, as MySQL adds
// some to JSON it returns.
func compact(t testing.TB, payload []byte) string {
	t.Helper()
	var out strings.Builder
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		t.Fatalf("payload %s isn't JSON: %v", payload, err)
	}
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(out.String())
}

func must[T any](t testing.TB) func(value T, err error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func ptr[T any](v T) *T { return &v }

// databaseURL is SETTINGS_TEST_DATABASE_URL, or an in-memory SQLite
// database.
func databaseURL() string {
	return cmp.Or(os.Getenv("SETTINGS_TEST_DATABASE_URL"), "sqlite::memory:")
}
