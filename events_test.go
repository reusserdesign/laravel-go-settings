package settings_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

// recorder keeps the events its listeners receive.
type recorder struct {
	mu     sync.Mutex
	events []any
}

func (r *recorder) record(event any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recorder) all() []any {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]any(nil), r.events...)
}

func listening(listeners ...laravel.Listener) laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Listeners = append(options.Listeners, listeners...)
	})
}

func TestLoadingDispatchesLoadingSettingsAndSettingsLoaded(t *testing.T) {
	events := &recorder{}
	client := newApp(t, listening(
		laravel.Listen(func(_ context.Context, e settings.LoadingSettings) error { events.record(e); return nil }),
		laravel.Listen(func(_ context.Context, e settings.SettingsLoaded) error { events.record(e); return nil }),
	))
	ctx := client.Context()
	migrateSimple(t, ctx)

	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	got := events.all()
	if len(got) != 2 {
		t.Fatalf("events = %#v", got)
	}
	loading, ok := got[0].(settings.LoadingSettings)
	if !ok || loading.Class != reflect.TypeFor[SimpleSettings]() || loading.Group != "dummy_simple" || string(loading.Properties["name"]) != `"Louis Armstrong"` {
		t.Errorf("first event = %#v", got[0])
	}
	loaded, ok := got[1].(settings.SettingsLoaded)
	if !ok || loaded.LoadedFromCache || loaded.Settings.(*SimpleSettings) != s {
		t.Errorf("second event = %#v", got[1])
	}
}

func TestALoadingSettingsListenerCanChangeTheProperties(t *testing.T) {
	client := newApp(t, listening(laravel.Listen(func(_ context.Context, e settings.LoadingSettings) error {
		e.Properties["name"] = json.RawMessage(`"Nina Simone"`)
		return nil
	})))
	ctx := client.Context()
	migrateSimple(t, ctx)

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Nina Simone" {
		t.Errorf("name = %q, want the listener's", s.Name)
	}
}

func TestSavingDispatchesSavingSettingsAndSettingsSaved(t *testing.T) {
	events := &recorder{}
	client := newApp(t, listening(
		laravel.Listen(func(_ context.Context, e settings.SavingSettings) error { events.record(e); return nil }),
		laravel.Listen(func(_ context.Context, e settings.SettingsSaved) error { events.record(e); return nil }),
	))
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))
	s.Name = "Rick Astley"

	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	got := events.all()
	if len(got) != 2 {
		t.Fatalf("events = %#v", got)
	}
	saving, ok := got[0].(settings.SavingSettings)
	if !ok || saving.Settings.(*SimpleSettings) != s || saving.OriginalValues.(*SimpleSettings).Name != "Louis Armstrong" {
		t.Errorf("first event = %#v", got[0])
	}
	if saved, ok := got[1].(settings.SettingsSaved); !ok || saved.Settings.(*SimpleSettings) != s {
		t.Errorf("second event = %#v", got[1])
	}
}

func TestASavingSettingsListenerCanChangeWhatsSaved(t *testing.T) {
	client := newApp(t, listening(laravel.Listen(func(_ context.Context, e settings.SavingSettings) error {
		e.Settings.(*SimpleSettings).Description = "Changed by a listener"
		return nil
	})))
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	if got := storedPayload(t, ctx, "dummy_simple", "description"); got != `"Changed by a listener"` {
		t.Errorf("description is stored as %s", got)
	}
}
