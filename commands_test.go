package settings_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
)

// inDirectory builds an application whose base path is a new directory, and
// returns both.
func inDirectory(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()
	dir := t.TempDir()

	return newApp(t, laraveltest.Env(map[string]string{"APP_BASE_PATH": dir})), dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(contents)
}

func TestMakeSettingWritesAClassAndListsIt(t *testing.T) {
	client, dir := inDirectory(t)

	client.Command("make:setting GeneralSettings --group=general").AssertSuccessful().
		AssertErrorOutputContains("Settings class [settings/general_settings.go] created successfully.")

	class := read(t, filepath.Join(dir, "settings", "general_settings.go"))
	for _, want := range []string{"package settings", "type GeneralSettings struct {", `func (GeneralSettings) Group() string { return "general" }`} {
		if !strings.Contains(class, want) {
			t.Errorf("the class doesn't contain %q:\n%s", want, class)
		}
	}
	discovered := read(t, filepath.Join(dir, "settings", "discovered.go"))
	if !strings.Contains(discovered, "var All = []interface{ Group() string }{\n\tGeneralSettings{},\n}") {
		t.Errorf("discovered.go:\n%s", discovered)
	}

	client.Command("make:settings MailSettings").AssertSuccessful()
	if discovered := read(t, filepath.Join(dir, "settings", "discovered.go")); !strings.Contains(discovered, "\tGeneralSettings{},\n\tMailSettings{},\n") {
		t.Errorf("discovered.go after the alias:\n%s", discovered)
	}
	if class := read(t, filepath.Join(dir, "settings", "mail_settings.go")); !strings.Contains(class, `return "default"`) {
		t.Errorf("a class without --group:\n%s", class)
	}

	client.Command("make:setting GeneralSettings").AssertFailed().AssertErrorOutputContains("GeneralSettings already exists!")
}

func TestMakeSettingWithAMigrationAndAPath(t *testing.T) {
	client, dir := inDirectory(t)

	client.Command("make:setting BillingSettings --group=billing --path=internal/config -m").AssertSuccessful()

	if class := read(t, filepath.Join(dir, "internal", "config", "billing_settings.go")); !strings.Contains(class, "package config") {
		t.Errorf("the class:\n%s", class)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "database", "settings", "*_create_billing_settings.go"))
	if len(matches) != 1 {
		t.Fatalf("migrations: %v", matches)
	}
	if migration := read(t, matches[0]); !strings.Contains(migration, `migrator.InGroup(ctx, "billing"`) {
		t.Errorf("the migration:\n%s", migration)
	}
}

func TestMakeSettingsMigration(t *testing.T) {
	client, dir := inDirectory(t)

	client.Command("make:settings-migration create_general_settings").AssertSuccessful().
		AssertErrorOutputContains("Setting migration [database/settings/")
	client.Command("make:settings-migration add_logo_to_general").AssertSuccessful()

	matches, _ := filepath.Glob(filepath.Join(dir, "database", "settings", "*_create_general_settings.go"))
	if len(matches) != 1 || !regexp.MustCompile(`/\d{4}_\d{2}_\d{2}_\d{6}_create_general_settings\.go$`).MatchString(filepath.ToSlash(matches[0])) {
		t.Fatalf("migrations: %v", matches)
	}
	migration := read(t, matches[0])
	for _, want := range []string{
		"package settings",
		`laravelsettings "github.com/reusserdesign/laravel-go-settings"`,
		"func createGeneralSettings(ctx context.Context) error {",
		`return migrator.InGroup(ctx, "general", func(group *laravelsettings.Blueprint) {`,
	} {
		if !strings.Contains(migration, want) {
			t.Errorf("the migration doesn't contain %q:\n%s", want, migration)
		}
	}
	list := read(t, filepath.Join(dir, "database", "settings", "migrations.go"))
	if !regexp.MustCompile(`(?s)var All = \[\]db\.Migration\{\n\t\{Name: "\d+_\d+_\d+_\d+_create_general_settings", Run: createGeneralSettings\},\n\t\{Name: "\d+_\d+_\d+_\d+_add_logo_to_general", Run: addLogoToGeneral\},\n\}`).MatchString(list) {
		t.Errorf("migrations.go:\n%s", list)
	}

	client.Command("make:settings-migration create_general_settings").AssertFailed().AssertErrorOutputContains("A CreateGeneralSettings class already exists.")
	client.Command("make:settings-migration 1bad").AssertFailed()

	client.Command("make:settings-migration create_mail_settings other/place").AssertSuccessful()
	if matches, _ := filepath.Glob(filepath.Join(dir, "other", "place", "*_create_mail_settings.go")); len(matches) != 1 {
		t.Errorf("a migration on a given path: %v", matches)
	}
}

func TestSettingsDiscover(t *testing.T) {
	client, dir := inDirectory(t)
	settingsDir := filepath.Join(dir, "settings")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := `package settings

type GeneralSettings struct{ SiteName string }

func (GeneralSettings) Group() string { return "general" }

type pointerSettings struct{}

func (*pointerSettings) Group() string { return "pointer" }

type unexported struct{}

func (unexported) Group() string { return "unexported" }

type NotSettings struct{}

func (NotSettings) Name() string { return "" }
`
	if err := os.WriteFile(filepath.Join(settingsDir, "all.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}

	client.Command("settings:discover").AssertSuccessful().AssertOutputContains("GeneralSettings")

	discovered := read(t, filepath.Join(settingsDir, "discovered.go"))
	if !strings.Contains(discovered, "// Code generated by settings:discover. DO NOT EDIT.") || !strings.Contains(discovered, "{\n\tGeneralSettings{},\n}") {
		t.Errorf("discovered.go:\n%s", discovered)
	}

	empty, _ := inDirectory(t)
	empty.Command("settings:discover").AssertFailed().AssertErrorOutputContains("doesn't exist")
}

// TestTheGeneratedCodeCompiles builds an application from what the make
// commands write, so the stubs stay valid Go that fits Config.
func TestTheGeneratedCodeCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a module")
	}
	client, dir := inDirectory(t)
	client.Command("make:setting GeneralSettings --group=general -m").AssertSuccessful()
	client.Command("make:settings-migration add_logo_to_general").AssertSuccessful()

	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// Start from this module's go.mod, so the app lists every module it
	// needs and builds from the module cache the tests already filled,
	// without looking up older versions of indirect dependencies.
	goMod := strings.Replace(read(t, "go.mod"), "module github.com/reusserdesign/laravel-go-settings", "module app", 1) +
		"\nrequire github.com/reusserdesign/laravel-go-settings v0.0.0\n\nreplace github.com/reusserdesign/laravel-go-settings => " + root + "\n"
	mainGo := `package main

import (
	settingsmigrations "app/database/settings"
	appsettings "app/settings"

	laravelsettings "github.com/reusserdesign/laravel-go-settings"
)

func main() {
	_ = laravelsettings.New(func(cfg *laravelsettings.Config) {
		cfg.Settings = appsettings.All
		cfg.Migrations = settingsmigrations.All
	})
}
`
	for name, contents := range map[string]string{"go.mod": goMod, "main.go": mainGo, "go.sum": read(t, "go.sum")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	build := exec.Command("go", "vet", "./...")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the generated code doesn't build: %v\n%s", err, out)
	}
}
