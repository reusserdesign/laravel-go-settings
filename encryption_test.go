package settings_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/crypt"

	settings "github.com/reusserdesign/laravel-go-settings"
)

func TestEncryptedPropertiesAreStoredEncrypted(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrate(t, ctx, "dummy_encrypted", func(b *settings.Blueprint) {
		b.AddEncrypted("secret", "")
		b.AddEncrypted("numbers", []int{})
		b.AddEncrypted("nothing", nil)
		b.Add("plain", "")
		b.Add("tags", []string{})
	})

	s := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx))
	s.Secret = "hunter2"
	s.Numbers = []int{4, 8, 15}
	s.Plain = "visible"
	must[struct{}](t)(struct{}{}, settings.Save(ctx, s))

	secret := storedPayload(t, ctx, "dummy_encrypted", "secret")
	if strings.Contains(secret, "hunter2") || !strings.HasPrefix(secret, `"`) {
		t.Errorf("secret is stored as %s", secret)
	}
	// Encrypted values are serialized as PHP's serialize would, as Laravel's
	// encrypt does, so the PHP package reads them.
	var encrypted string
	if err := json.Unmarshal([]byte(secret), &encrypted); err != nil {
		t.Fatal(err)
	}
	if plain := must[string](t)(crypt.DecryptString(ctx, encrypted)); plain != `s:7:"hunter2";` {
		t.Errorf("the secret decrypts to %q", plain)
	}
	var numbers string
	_ = json.Unmarshal([]byte(storedPayload(t, ctx, "dummy_encrypted", "numbers")), &numbers)
	if plain := must[string](t)(crypt.DecryptString(ctx, numbers)); plain != `a:3:{i:0;i:4;i:1;i:8;i:2;i:15;}` {
		t.Errorf("the numbers decrypt to %q", plain)
	}
	if got := storedPayload(t, ctx, "dummy_encrypted", "nothing"); got != "null" {
		t.Errorf("a null encrypted property is stored as %s", got)
	}
	if got := storedPayload(t, ctx, "dummy_encrypted", "plain"); got != `"visible"` {
		t.Errorf("plain is stored as %s", got)
	}

	again := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx))
	if again.Secret != "hunter2" || !slices.Equal(again.Numbers, []int{4, 8, 15}) || again.Nothing != nil {
		t.Errorf("reloaded %+v", again)
	}
}

func TestItReadsValuesThePHPPackageEncrypted(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	repository := &settings.DatabaseRepository{}
	for name, serialized := range map[string]string{
		"secret":  `s:12:"from Laravel";`,
		"numbers": `a:2:{i:0;i:1;i:1;i:2;}`,
	} {
		encrypted := must[string](t)(crypt.EncryptString(ctx, serialized))
		payload := must[[]byte](t)(json.Marshal(encrypted))
		if err := repository.CreateProperty(ctx, "dummy_encrypted", name, payload, false); err != nil {
			t.Fatal(err)
		}
	}
	// A value crypt.Encrypt encrypted, as JSON, reads too.
	encrypted := must[string](t)(crypt.Encrypt(ctx, "from Go"))
	if err := repository.CreateProperty(ctx, "dummy_encrypted", "nothing", must[[]byte](t)(json.Marshal(encrypted)), false); err != nil {
		t.Fatal(err)
	}
	migrate(t, ctx, "dummy_encrypted", func(b *settings.Blueprint) {
		b.Add("plain", "")
		b.Add("tags", nil)
	})

	s := must[*EncryptedSettings](t)(settings.Get[EncryptedSettings](ctx))

	if s.Secret != "from Laravel" || !slices.Equal(s.Numbers, []int{1, 2}) || s.Nothing == nil || *s.Nothing != "from Go" {
		t.Errorf("read %+v", s)
	}
}

func TestAValueThatDoesntDecryptIsAnError(t *testing.T) {
	client := newApp(t)
	ctx := client.Context()
	migrate(t, ctx, "dummy_encrypted", func(b *settings.Blueprint) {
		b.Add("secret", "not encrypted")
		b.AddEncrypted("numbers", nil)
		b.Add("nothing", nil)
		b.Add("plain", "")
		b.Add("tags", nil)
	})

	if _, err := settings.Get[EncryptedSettings](ctx); err == nil || !strings.Contains(err.Error(), "decrypting secret") {
		t.Errorf("got %v, want a decryption error", err)
	}
}
