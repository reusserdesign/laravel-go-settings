// Package settingstest fakes settings in an application's tests, as
// spatie/laravel-settings' Settings::fake does:
//
//	func TestTheHomePageShowsTheSiteName(t *testing.T) {
//		client := tests.New(t)
//		settingstest.Fake[appsettings.GeneralSettings](t, client, map[string]any{
//			"site_name": "Laravel",
//		})
//
//		client.Get("/").AssertOK().AssertSee("Laravel")
//	}
package settingstest

import (
	"testing"

	"go.laravel.com/laraveltest"

	settings "github.com/reusserdesign/laravel-go-settings"
)

// Fake makes settings.Get return settings of class T with values, by
// property name, for the rest of the test. Properties values leaves out are
// read from the repository. It returns the fake.
func Fake[T settings.Settings](t testing.TB, c *laraveltest.Client, values map[string]any) *T {
	t.Helper()

	return fake[T](t, c, values, true)
}

// FakeOnly fakes T with values, as Fake does, without reading the
// repository: it fails the test unless values has every property.
func FakeOnly[T settings.Settings](t testing.TB, c *laraveltest.Client, values map[string]any) *T {
	t.Helper()

	return fake[T](t, c, values, false)
}

// Use makes settings.Get return copies of value for the rest of the test.
func Use[T settings.Settings](t testing.TB, c *laraveltest.Client, value T) {
	t.Helper()
	settings.FakeValue(c.Context(), value)
}

func fake[T settings.Settings](t testing.TB, c *laraveltest.Client, values map[string]any, loadMissing bool) *T {
	t.Helper()
	ctx := c.Context()
	faked, err := settings.Fake[T](ctx, values, loadMissing)
	if err != nil {
		var zero T
		t.Fatalf("settingstest: faking %T: %v", zero, err)
	}

	return faked
}
