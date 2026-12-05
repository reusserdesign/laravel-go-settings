package settings_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

func migrateDummy(t testing.TB, ctx context.Context, dateTime time.Time) {
	t.Helper()
	brussels, _ := time.LoadLocation("Europe/Brussels")
	migrate(t, ctx, "dummy", func(b *settings.Blueprint) {
		b.Add("string", "Ruben")
		b.Add("bool", false)
		b.Add("int", 42)
		b.Add("float", 4.2)
		b.Add("array", []string{"John", "Ringo", "Paul", "George"})
		b.Add("nullable_string", nil)
		b.Add("dto", map[string]any{"name": "Freek"})
		b.Add("dto_array", []Data{{Name: "Seb"}, {Name: "Adriaan"}})
		b.Add("date_time", dateTime)
		b.Add("nullable_time", nil)
		b.Add("zone", brussels)
		b.Add("timeout", 90*time.Second)
		b.Add("status", "active")
	})
}

func TestItLoadsSettings(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	dateTime := time.Date(1994, 5, 16, 12, 0, 0, 0, time.UTC)
	migrateDummy(t, ctx, dateTime)

	s := must[*DummySettings](t)(settings.Get[DummySettings](ctx))

	switch {
	case s.String != "Ruben", s.Bool, s.Int != 42, s.Float != 4.2:
		t.Errorf("scalars = %q %v %d %v", s.String, s.Bool, s.Int, s.Float)
	case !slices.Equal(s.Array, []string{"John", "Ringo", "Paul", "George"}):
		t.Errorf("array = %v", s.Array)
	case s.NullableString != nil, s.NullableTime != nil:
		t.Errorf("nullable = %v %v", s.NullableString, s.NullableTime)
	case s.DTO != Data{Name: "Freek"}, !slices.Equal(s.DTOArray, []Data{{Name: "Seb"}, {Name: "Adriaan"}}):
		t.Errorf("data = %v %v", s.DTO, s.DTOArray)
	case !s.DateTime.Equal(dateTime):
		t.Errorf("date_time = %v, want %v", s.DateTime, dateTime)
	case s.Zone == nil || s.Zone.String() != "Europe/Brussels":
		t.Errorf("zone = %v", s.Zone)
	case s.Timeout != 90*time.Second, s.Status != "active":
		t.Errorf("timeout, status = %v %q", s.Timeout, s.Status)
	}

	// Times are stored in DATE_ATOM format and durations as Go durations, as
	// the global casts write them.
	if got := storedPayload(t, ctx, "dummy", "date_time"); got != `"1994-05-16T12:00:00Z"` {
		t.Errorf("date_time is stored as %s", got)
	}
	if got := storedPayload(t, ctx, "dummy", "timeout"); got != `"1m30s"` {
		t.Errorf("timeout is stored as %s", got)
	}
	if got := storedPayload(t, ctx, "dummy", "zone"); got != `"Europe/Brussels"` {
		t.Errorf("zone is stored as %s", got)
	}
}

func TestLoadingFailsWhenSettingsAreMissing(t *testing.T) {
	client := newApp(t)

	_, err := settings.Get[SimpleSettings](client.Context())

	var missing *settings.MissingSettingsError
	if !errors.As(err, &missing) || missing.Operation != "loading" || !slices.Equal(missing.Properties, []string{"name", "description"}) {
		t.Fatalf("got %v, want the missing properties", err)
	}
	if !strings.Contains(err.Error(), "Tried loading settings 'github.com/reusserdesign/laravel-go-settings_test.SimpleSettings', and the following properties were missing: name, description") {
		t.Errorf("message = %q", err)
	}
}

func TestADefaultFillsInAMissingProperty(t *testing.T) {
	client := newApp(t)

	s := must[*DefaultSettings](t)(settings.Get[DefaultSettings](client.Context()))

	if s.Site != "spatie.be" {
		t.Errorf("site = %q, want the default", s.Site)
	}
}

// PartlyDefaultSettings have a default for one property but not the other.
type PartlyDefaultSettings struct {
	Site string `json:"site"`
	Name string `json:"name"`
}

func (PartlyDefaultSettings) Group() string { return "dummy_settings_with_default_value" }

func (PartlyDefaultSettings) Defaults() map[string]any { return map[string]any{"site": "spatie.be"} }

func TestADefaultDoesntCoverAPropertyWithout(t *testing.T) {
	client := newApp(t)

	_, err := settings.Get[PartlyDefaultSettings](client.Context())

	var missing *settings.MissingSettingsError
	if !errors.As(err, &missing) || !slices.Equal(missing.Properties, []string{"name"}) {
		t.Fatalf("got %v, want name missing", err)
	}
}

func TestItSavesSettings(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateDummy(t, ctx, time.Date(1994, 5, 16, 12, 0, 0, 0, time.UTC))

	s := must[*DummySettings](t)(settings.Get[DummySettings](ctx))
	s.String = "Brent"
	s.Bool = true
	s.Int = 69
	s.Array = []string{"Bono", "Adam", "The Edge"}
	s.NullableString = ptr("not null")
	s.DTO = Data{Name: "Rias"}
	s.DateTime = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	s.Timeout = time.Hour
	s.Zone = time.UTC
	if err := settings.Save(ctx, s); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"string":          `"Brent"`,
		"bool":            `true`,
		"int":             `69`,
		"array":           `["Bono","Adam","The Edge"]`,
		"nullable_string": `"not null"`,
		"dto":             `{"name":"Rias"}`,
		"date_time":       `"2020-01-02T03:04:05Z"`,
		"timeout":         `"1h0m0s"`,
		"zone":            `"UTC"`,
	} {
		if got := storedPayload(t, ctx, "dummy", name); got != want {
			t.Errorf("%s is stored as %s, want %s", name, got, want)
		}
	}

	again := must[*DummySettings](t)(settings.Get[DummySettings](ctx))
	if again.String != "Brent" || again.Timeout != time.Hour || *again.NullableString != "not null" || !again.DateTime.Equal(s.DateTime) {
		t.Errorf("reloaded %+v", again)
	}
}

func TestSettingsThatDontExistCantBeSaved(t *testing.T) {
	client := newApp(t)

	err := settings.Save(client.Context(), &SimpleSettings{Name: "Brent"})

	var missing *settings.MissingSettingsError
	if !errors.As(err, &missing) || missing.Operation != "saving" {
		t.Fatalf("got %v, want missing settings while saving", err)
	}
}

func TestDefaultsMustBeMigratedBeforeSaving(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()

	s := must[*DefaultSettings](t)(settings.Get[DefaultSettings](ctx))
	s.Site = "flareapp.io"
	var missing *settings.MissingSettingsError
	if err := settings.Save(ctx, s); !errors.As(err, &missing) {
		t.Fatalf("saving an unmigrated default: got %v, want missing settings", err)
	}

	migrate(t, ctx, "dummy_settings_with_default_value", func(b *settings.Blueprint) {
		b.Add("site", "flareapp.io")
	})
	s = must[*DefaultSettings](t)(settings.Get[DefaultSettings](ctx))
	if s.Site != "flareapp.io" {
		t.Fatalf("site = %q, want the migrated value", s.Site)
	}
	s.Site = "mailcoach.app"
	if err := settings.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	if got := storedPayload(t, ctx, "dummy_settings_with_default_value", "site"); got != `"mailcoach.app"` {
		t.Errorf("site is stored as %s", got)
	}
}

func TestLockedPropertiesKeepTheirValueWhenSaving(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)

	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	if err := settings.Lock[SimpleSettings](ctx, "description"); err != nil {
		t.Fatal(err)
	}
	s.Name = "Nina Simone"
	s.Description = "Sinnerman"
	if err := settings.Save(ctx, s); err != nil {
		t.Fatal(err)
	}

	if s.Name != "Nina Simone" || s.Description != "Hello Dolly" {
		t.Errorf("after saving: %+v, want the locked description kept", s)
	}
	if locked := must[[]string](t)(settings.LockedProperties[SimpleSettings](ctx)); !slices.Equal(locked, []string{"description"}) {
		t.Errorf("locked = %v", locked)
	}
	if got := storedPayload(t, ctx, "dummy_simple", "description"); got != `"Hello Dolly"` {
		t.Errorf("description is stored as %s", got)
	}
}

func TestLockingAndUnlockingBetweenSaves(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	must[struct{}](t)(struct{}{}, settings.Lock[SimpleSettings](ctx, "name"))
	s.Name = "Nina Simone"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))
	if s.Name != "Louis Armstrong" {
		t.Errorf("locked name = %q", s.Name)
	}
	if locked := must[bool](t)(settings.IsLocked[SimpleSettings](ctx, "name")); !locked {
		t.Error("name isn't locked")
	}
	if unlocked := must[bool](t)(settings.IsUnlocked[SimpleSettings](ctx, "description")); !unlocked {
		t.Error("description is locked")
	}

	must[struct{}](t)(struct{}{}, settings.Unlock[SimpleSettings](ctx, "name"))
	s.Name = "Nina Simone"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))
	if s.Name != "Nina Simone" {
		t.Errorf("unlocked name = %q", s.Name)
	}
	if locked := must[bool](t)(settings.IsLocked[SimpleSettings](ctx, "name")); locked {
		t.Error("name is still locked")
	}
}

func TestFillingSettings(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)

	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	if err := settings.Fill(s, map[string]any{"name": "Nina Simone"}); err != nil {
		t.Fatal(err)
	}
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	again := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	if again.Name != "Nina Simone" || again.Description != "Hello Dolly" {
		t.Errorf("after filling: %+v", again)
	}

	if err := settings.Fill(s, map[string]any{"band": "Queen"}); err == nil || !strings.Contains(err.Error(), `no property "band"`) {
		t.Errorf("filling an unknown property: %v", err)
	}
	d := &DummySettings{}
	if err := settings.Fill(d, map[string]any{"int": 7.0, "date_time": "2020-01-02T03:04:05Z", "dto": map[string]any{"name": "Seb"}}); err != nil {
		t.Fatal(err)
	}
	if d.Int != 7 || d.DateTime.Year() != 2020 || d.DTO.Name != "Seb" {
		t.Errorf("converted fill: %+v", d)
	}
}

func TestRefreshReadsChangesMadeElsewhere(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	other := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	other.Name = "Nina Simone"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, other))

	if s.Name != "Louis Armstrong" {
		t.Fatalf("name = %q before refreshing", s.Name)
	}
	if err := settings.Refresh(ctx, s); err != nil {
		t.Fatal(err)
	}
	if s.Name != "Nina Simone" {
		t.Errorf("name = %q after refreshing", s.Name)
	}
}

func TestCustomCasts(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrate(t, ctx, "dummy_cast", func(b *settings.Blueprint) {
		// A Money value goes through the registered class's cast.
		b.Add("price", Money{Cents: 1250, Currency: "EUR"})
	})
	if got := storedPayload(t, ctx, "dummy_cast", "price"); got != `"12.50 EUR"` {
		t.Fatalf("price is stored as %s", got)
	}

	s := must[*CastSettings](t)(settings.Get[CastSettings](ctx))
	if s.Price != (Money{Cents: 1250, Currency: "EUR"}) {
		t.Fatalf("price = %+v", s.Price)
	}
	s.Price.Cents = 999
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))
	if got := storedPayload(t, ctx, "dummy_cast", "price"); got != `"9.99 EUR"` {
		t.Errorf("saved price is stored as %s", got)
	}
}

func TestAGlobalCastOfTheApplicationsOwn(t *testing.T) {
	client := newAppWith(t, func(cfg *settings.Config) {
		cfg.Casts[reflect.TypeFor[Money]()] = moneyCast
		cfg.Settings = append(cfg.Settings, PriceSettings{})
	})
	ctx := client.Context()
	migrate(t, ctx, "prices", func(b *settings.Blueprint) {
		b.Add("total", Money{Cents: 100, Currency: "USD"})
	})

	if got := storedPayload(t, ctx, "prices", "total"); got != `"1.00 USD"` {
		t.Fatalf("total is stored as %s", got)
	}
	if s := must[*PriceSettings](t)(settings.Get[PriceSettings](ctx)); s.Total.Cents != 100 {
		t.Errorf("total = %+v", s.Total)
	}
}

// PriceSettings have a Money property without a cast of their own.
type PriceSettings struct {
	Total Money `json:"total"`
}

func (PriceSettings) Group() string { return "prices" }

func TestADurationStoredAsSecondsReads(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateDummy(t, ctx, time.Now())
	repository := &settings.DatabaseRepository{}
	if err := repository.UpdatePropertiesPayload(ctx, "dummy", map[string]json.RawMessage{"timeout": json.RawMessage(`30`)}); err != nil {
		t.Fatal(err)
	}

	if s := must[*DummySettings](t)(settings.Get[DummySettings](ctx)); s.Timeout != 30*time.Second {
		t.Errorf("timeout = %v, want 30s", s.Timeout)
	}
}

func TestTheSettingsClassesAreChecked(t *testing.T) {
	for name, s := range map[string]settings.Settings{
		"not a struct":     notAStruct("x"),
		"dotted group":     dottedGroup{},
		"unknown cast":     unknownCast{},
		"unknown default":  unknownDefault{},
		"twice named prop": twiceNamed{},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := laravel.New(laravel.Options{
				Config:   laraveltest.Config(),
				Env:      config.NewEnv(nil),
				Packages: []laravel.Package{settings.New(func(cfg *settings.Config) { cfg.Settings = []settings.Settings{s} })},
			})
			if err == nil {
				t.Fatal("the application started")
			}
		})
	}

	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"SETTINGS_DEFAULT_REPOSITORY": "files"}),
		Packages: []laravel.Package{settings.New()},
	})
	if err == nil || !strings.Contains(err.Error(), `"files" isn't configured`) {
		t.Errorf("an unknown default repository: %v", err)
	}
}

type notAStruct string

func (notAStruct) Group() string { return "x" }

type dottedGroup struct{}

func (dottedGroup) Group() string { return "a.b" }

type unknownCast struct{ Name string }

func (unknownCast) Group() string { return "x" }
func (unknownCast) Casts() map[string]settings.Cast {
	return map[string]settings.Cast{"other": settings.TimeCast{}}
}

type unknownDefault struct{ Name string }

func (unknownDefault) Group() string            { return "x" }
func (unknownDefault) Defaults() map[string]any { return map[string]any{"other": 1} }

type twiceNamed struct {
	Name  string
	Other string `json:"name"`
}

func (twiceNamed) Group() string { return "x" }
