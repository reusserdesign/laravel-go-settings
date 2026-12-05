package settings_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
	"github.com/reusserdesign/laravel-go-settings/settingstest"
)

// queryCounter counts the select queries on the settings table once
// started.
type queryCounter struct {
	on, n atomic.Int64
}

func (c *queryCounter) option() laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
			if c.on.Load() == 1 && strings.Contains(q.SQL, "settings") && strings.HasPrefix(q.SQL, "select") {
				c.n.Add(1)
			}
		}
	})
}

func (c *queryCounter) start() func() int {
	c.on.Store(1)

	return func() int { return int(c.n.Load()) }
}

func TestFakingSettings(t *testing.T) {
	counter := &queryCounter{}
	client := newApp(t, counter.option())
	ctx := client.Context()
	migrateSimple(t, ctx)
	queries := counter.start()

	settingstest.Fake[SimpleSettings](t, client, map[string]any{
		"name":        "Louis Armstrong",
		"description": "La vie en rose",
	})
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	if n := queries(); n != 0 {
		t.Errorf("faking with every property ran %d queries", n)
	}
	if s.Name != "Louis Armstrong" || s.Description != "La vie en rose" {
		t.Errorf("faked %+v", s)
	}
	// Get returns a copy, so changing one doesn't change the fake.
	s.Name = "Changed"
	if again := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); again.Name != "Louis Armstrong" {
		t.Errorf("the fake changed to %q", again.Name)
	}
}

func TestAFakeLoadsOnlyThePropertiesNotGiven(t *testing.T) {
	counter := &queryCounter{}
	client := newApp(t, counter.option())
	ctx := client.Context()
	migrate(t, ctx, "dummy_simple", func(b *settings.Blueprint) {
		b.Add("name", "Rick Astley")
	})
	queries := counter.start()

	settingstest.Fake[SimpleSettings](t, client, map[string]any{"description": "Never gonna give you up"})
	s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx))

	if n := queries(); n != 1 {
		t.Errorf("faking ran %d queries, want the one reading the group", n)
	}
	if s.Name != "Rick Astley" || s.Description != "Never gonna give you up" {
		t.Errorf("faked %+v", s)
	}
}

func TestAFakeCanRefuseToLoadMissingProperties(t *testing.T) {
	counter := &queryCounter{}
	client := newApp(t, counter.option())
	ctx := client.Context()
	migrate(t, ctx, "dummy_simple", func(b *settings.Blueprint) {
		b.Add("name", "Rick Astley")
	})
	queries := counter.start()

	_, err := settings.Fake[SimpleSettings](ctx, map[string]any{}, false)

	var missing *settings.MissingSettingsError
	if !errors.As(err, &missing) || missing.Operation != "loading fake" || !slices.Equal(missing.Properties, []string{"name", "description"}) {
		t.Errorf("got %v, want missing settings", err)
	}
	if n := queries(); n != 0 {
		t.Errorf("ran %d queries", n)
	}
}

func TestUsingAFakeValueAndUnfaking(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)

	settingstest.Use(t, client, SimpleSettings{Name: "Faked", Description: "Value"})
	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Faked" {
		t.Errorf("name = %q, want the fake", s.Name)
	}
	settingstest.FakeOnly[SimpleSettings](t, client, map[string]any{"name": "Only", "description": "Given"})
	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Only" {
		t.Errorf("name = %q, want the second fake", s.Name)
	}

	settings.Unfake[SimpleSettings](ctx)
	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Louis Armstrong" {
		t.Errorf("name = %q after unfaking", s.Name)
	}
}

func TestSavingAFakeStoresItAndKeepsFaking(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrateSimple(t, ctx)
	s := settingstest.Fake[SimpleSettings](t, client, map[string]any{"name": "Faked"})

	s.Description = "Saved"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	if got := storedPayload(t, ctx, "dummy_simple", "name"); got != `"Faked"` {
		t.Errorf("name is stored as %s", got)
	}
	if again := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); again.Description != "Saved" {
		t.Errorf("the fake holds %+v after saving", again)
	}
}
