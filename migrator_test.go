package settings_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

func TestTheMigratorAddsProperties(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator

	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.enabled", true))

	if got := storedPayload(t, ctx, "compliance", "enabled"); got != "true" {
		t.Errorf("enabled is stored as %s", got)
	}
	if exists := must[bool](t)(m.Exists(ctx, "compliance.enabled")); !exists {
		t.Error("the property doesn't exist")
	}
	var exists *settings.SettingAlreadyExistsError
	if err := m.Add(ctx, "compliance.enabled", false); !errors.As(err, &exists) || err.Error() != "Could not create setting compliance.enabled because it already exists" {
		t.Errorf("adding it again: %v", err)
	}
}

func TestTheMigratorRenamesProperties(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator
	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.enabled", true))
	must[struct{}](t)(struct{}{}, settings.Lock[CompliantSettings](ctx, "enabled"))

	must[struct{}](t)(struct{}{}, m.Rename(ctx, "compliance.enabled", "other.active"))

	if exists := must[bool](t)(m.Exists(ctx, "compliance.enabled")); exists {
		t.Error("the old property still exists")
	}
	if got := storedPayload(t, ctx, "other", "active"); got != "true" {
		t.Errorf("active is stored as %s", got)
	}
	if locked := must[[]string](t)((&settings.DatabaseRepository{}).LockedProperties(ctx, "other")); len(locked) != 1 || locked[0] != "active" {
		t.Errorf("the renamed property isn't locked: %v", locked)
	}

	var missing *settings.SettingDoesNotExistError
	if err := m.Rename(ctx, "compliance.enabled", "compliance.other"); !errors.As(err, &missing) || !strings.Contains(err.Error(), "Could not rename setting compliance.enabled to compliance.other because it does not exist") {
		t.Errorf("renaming a missing property: %v", err)
	}
	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.enabled", false))
	var exists *settings.SettingAlreadyExistsError
	if err := m.Rename(ctx, "compliance.enabled", "other.active"); !errors.As(err, &exists) || !strings.Contains(err.Error(), "rename setting compliance.enabled to other.active because it already exists") {
		t.Errorf("renaming onto an existing property: %v", err)
	}
}

// CompliantSettings name the compliance group, so they can be locked.
type CompliantSettings struct {
	Enabled bool `json:"enabled"`
}

func (CompliantSettings) Group() string { return "compliance" }

func TestTheMigratorDeletesProperties(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator
	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.enabled", true))

	must[struct{}](t)(struct{}{}, m.Delete(ctx, "compliance.enabled"))

	if exists := must[bool](t)(m.Exists(ctx, "compliance.enabled")); exists {
		t.Error("the property still exists")
	}
	var missing *settings.SettingDoesNotExistError
	if err := m.Delete(ctx, "compliance.enabled"); !errors.As(err, &missing) || err.Error() != "Could not delete setting compliance.enabled because it does not exist" {
		t.Errorf("deleting it again: %v", err)
	}
	if err := m.DeleteIfExists(ctx, "compliance.enabled"); err != nil {
		t.Errorf("deleting it if it exists: %v", err)
	}
}

func TestTheMigratorUpdatesProperties(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator
	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.count", 1))
	must[struct{}](t)(struct{}{}, m.Add(ctx, "compliance.at", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))

	must[struct{}](t)(struct{}{}, m.Update(ctx, "compliance.count", func(count int) int { return count + 41 }))
	must[struct{}](t)(struct{}{}, m.Update(ctx, "compliance.at", func(at time.Time) time.Time { return at.AddDate(1, 0, 0) }))

	if got := storedPayload(t, ctx, "compliance", "count"); got != "42" {
		t.Errorf("count is stored as %s", got)
	}
	if got := storedPayload(t, ctx, "compliance", "at"); got != `"2021-01-01T00:00:00Z"` {
		t.Errorf("at is stored as %s", got)
	}
	var missing *settings.SettingDoesNotExistError
	if err := m.Update(ctx, "compliance.missing", func(v any) any { return v }); !errors.As(err, &missing) || err.Error() != "Could not edit setting compliance.missing because it does not exist" {
		t.Errorf("updating a missing property: %v", err)
	}
}

func TestTheMigratorEncryptsAndDecryptsProperties(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator
	must[struct{}](t)(struct{}{}, m.AddEncrypted(ctx, "dummy_encrypted.secret", "first"))
	if got := storedPayload(t, ctx, "dummy_encrypted", "secret"); strings.Contains(got, "first") {
		t.Fatalf("an encrypted property is stored as %s", got)
	}

	must[struct{}](t)(struct{}{}, m.UpdateEncrypted(ctx, "dummy_encrypted.secret", func(s string) string { return s + " and second" }))
	must[struct{}](t)(struct{}{}, m.Decrypt(ctx, "dummy_encrypted.secret"))
	if got := storedPayload(t, ctx, "dummy_encrypted", "secret"); got != `"first and second"` {
		t.Fatalf("the decrypted property is stored as %s", got)
	}

	must[struct{}](t)(struct{}{}, m.Encrypt(ctx, "dummy_encrypted.secret"))
	must[struct{}](t)(struct{}{}, m.AddEncrypted(ctx, "dummy_encrypted.numbers", []int{1, 2}))
	migrate(t, ctx, "dummy_encrypted", func(b *settings.Blueprint) {
		b.Add("nothing", nil)
		b.Add("plain", "")
		b.Add("tags", nil)
	})
	if s := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx)); s.Secret != "first and second" {
		t.Errorf("secret = %q", s.Secret)
	}
}

func TestInGroupNamesPropertiesWithoutTheGroup(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator

	err := m.InGroup(ctx, "compliance", func(b *settings.Blueprint) {
		b.Add("one", 1)
		b.Add("two", 2)
		b.AddEncrypted("secret", "s")
		b.Rename("two", "deux")
		b.Update("one", func(v int) int { return v * 10 })
		b.UpdateEncrypted("secret", func(s string) string { return s + "!" })
		b.Encrypt("one")
		b.Decrypt("one")
		b.Decrypt("secret")
		b.Delete("deux")
		b.DeleteIfExists("deux")
		if b.Err() != nil {
			t.Errorf("so far: %v", b.Err())
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := storedPayload(t, ctx, "compliance", "one"); got != "10" {
		t.Errorf("one is stored as %s", got)
	}
	if got := storedPayload(t, ctx, "compliance", "secret"); got != `"s!"` {
		t.Errorf("secret is stored as %s", got)
	}

	// The first error stops the group's changes.
	err = m.InGroup(ctx, "compliance", func(b *settings.Blueprint) {
		b.Delete("missing")
		b.Add("three", 3)
	})
	var missing *settings.SettingDoesNotExistError
	if !errors.As(err, &missing) {
		t.Errorf("got %v, want the first error", err)
	}
	if exists := must[bool](t)(m.Exists(ctx, "compliance.three")); exists {
		t.Error("a change after the failed one ran")
	}
}

func TestPropertiesMustBeNamedGroupDotName(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	var m settings.Migrator

	for _, property := range []string{"plain", "a.b.c", ".name", "group."} {
		if err := m.Add(ctx, property, 1); !errors.Is(err, settings.ErrInvalidSettingName) {
			t.Errorf("adding %q: %v", property, err)
		}
	}
}

func TestTheMigratorUsesTheRepositoryItNames(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	m := settings.Migrator{Repository: "redis"}

	must[struct{}](t)(struct{}{}, m.Add(ctx, "dummy_redis.name", "In Redis"))

	if s := must[*RedisSettings](t)(settings.Get[RedisSettings](ctx)); s.Name != "In Redis" {
		t.Errorf("name = %q", s.Name)
	}
	if exists := must[bool](t)(settings.Migrator{}.Exists(ctx, "dummy_redis.name")); exists {
		t.Error("the property is in the database too")
	}
	if err := (settings.Migrator{Repository: "files"}).Add(ctx, "a.b", 1); err == nil || !strings.Contains(err.Error(), `no repository named "files"`) {
		t.Errorf("an unknown repository: %v", err)
	}
}

func createSimpleSettings(ctx context.Context) error {
	var migrator settings.Migrator

	return migrator.InGroup(ctx, "dummy_simple", func(group *settings.Blueprint) {
		group.Add("name", "From a migration")
		group.Add("description", "Ran by migrate")
	})
}

// createEncryptedSettings encrypts, which needs the application's key
// though the migrator's context may not carry the application.
func createEncryptedSettings(ctx context.Context) error {
	var migrator settings.Migrator

	return migrator.InGroup(ctx, "dummy_encrypted", func(group *settings.Blueprint) {
		group.AddEncrypted("secret", "encrypted by a migration")
		group.AddEncrypted("numbers", nil)
		group.Add("nothing", nil)
		group.Add("plain", "")
		group.Add("tags", nil)
	})
}

func TestSettingsMigrationsRunWithTheApplicationsMigrations(t *testing.T) {
	if !strings.HasPrefix(databaseURL(), "sqlite") {
		t.Skip("RefreshDatabase migrates a server's test database once for the whole binary, without this test's migrations")
	}
	client := newAppWith(t, func(cfg *settings.Config) {
		cfg.Migrations = []db.Migration{
			{Name: "2026_12_04_000000_create_simple_settings", Run: createSimpleSettings},
			{Name: "2026_12_04_000001_create_encrypted_settings", Run: createEncryptedSettings},
		}
	})
	ctx := client.Context()
	if s := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx)); s.Secret != "encrypted by a migration" {
		t.Errorf("secret = %q", s.Secret)
	}

	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "From a migration" {
		t.Errorf("name = %q", s.Name)
	}
	ran := must[[]string](t)(db.Table("migrations").OrderBy("migration").Pluck[string](ctx, "migration"))
	if len(ran) != 3 || ran[0] != "2022_12_14_083707_create_settings_table" || ran[1] != "2026_12_04_000000_create_simple_settings" {
		t.Errorf("the migrations table lists %v", ran)
	}
}

func TestAFailedSettingsMigrationRollsBack(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()

	err := db.Transaction(ctx, func(ctx context.Context) error {
		var m settings.Migrator
		return m.InGroup(ctx, "compliance", func(b *settings.Blueprint) {
			b.Add("one", 1)
			b.Add("one", 2)
		})
	})

	if err == nil {
		t.Fatal("the migration succeeded")
	}
	if exists := must[bool](t)(settings.Migrator{}.Exists(ctx, "compliance.one")); exists {
		t.Error("the first change wasn't rolled back")
	}
}

func TestATableOfAnotherName(t *testing.T) {
	if !strings.HasPrefix(databaseURL(), "sqlite") {
		t.Skip("RefreshDatabase migrates a server's test database once for the whole binary, without this test's migrations")
	}
	client := newApp(t, laraveltest.Env(map[string]string{"SETTINGS_DATABASE_TABLE": "app_settings"}))
	ctx := client.Context()

	migrateSimple(t, ctx)

	if n := must[int](t)(db.Table("app_settings").Count(ctx)); n != 2 {
		t.Errorf("app_settings has %d rows", n)
	}
	if s := must[*SimpleSettings](t)(settings.Get[SimpleSettings](ctx)); s.Name != "Louis Armstrong" {
		t.Errorf("name = %q", s.Name)
	}
}
