package settings

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/reusserdesign/laravel-go-settings/internal/phpserial"
)

// encryptPayload returns the stored payload of an encrypted property: its
// value encrypted with the application's key, as a JSON string. The value is
// serialized as PHP's serialize would before it's encrypted, as Laravel's
// encrypt does, so the PHP package can read it. Null stays null.
// The key is the application's APP_KEY, with APP_PREVIOUS_KEYS for reading.
func encryptPayload(ctx context.Context, payload json.RawMessage) (json.RawMessage, error) {
	if isNull(payload) {
		return json.RawMessage("null"), nil
	}
	serialized, err := phpserial.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("settings: couldn't serialize an encrypted property: %w", err)
	}
	encrypter, err := From(ctx).encrypter()
	if err != nil {
		return nil, err
	}
	encrypted := encrypter.EncryptString(string(serialized))

	return json.Marshal(encrypted)
}

// decryptPayload returns the value of an encrypted property's stored payload.
// It reads values the PHP package encrypted, and JSON that crypt.Encrypt
// encrypted.
func decryptPayload(ctx context.Context, payload json.RawMessage) (json.RawMessage, error) {
	if isNull(payload) {
		return json.RawMessage("null"), nil
	}
	var encrypted string
	if err := json.Unmarshal(payload, &encrypted); err != nil {
		return nil, fmt.Errorf("settings: an encrypted property isn't stored as a string")
	}
	encrypter, err := From(ctx).encrypter()
	if err != nil {
		return nil, err
	}
	plaintext, err := encrypter.DecryptString(encrypted)
	if err != nil {
		return nil, err
	}
	if value, err := phpserial.Unmarshal([]byte(plaintext)); err == nil {
		return value, nil
	}
	if json.Valid([]byte(plaintext)) {
		return json.RawMessage(plaintext), nil
	}

	return nil, fmt.Errorf("settings: an encrypted property holds neither a serialized PHP value nor JSON")
}
