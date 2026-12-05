package settings

import (
	"encoding/json"
	"reflect"
)

// LoadingSettings is dispatched after a settings class's properties are read
// from the repository, before defaults fill in missing ones and they're
// decoded into the struct. Listeners may change Properties, which hold the
// decrypted JSON payloads, to change what's loaded. It isn't dispatched for
// settings read from the cache.
type LoadingSettings struct {
	// Class is the settings type.
	Class reflect.Type
	// Group is the settings class's group.
	Group string
	// Properties are the payloads read, by property name.
	Properties map[string]json.RawMessage
}

// AtDispatch runs the listeners right away, even in a transaction, so their
// changes to Properties are loaded.
func (LoadingSettings) AtDispatch() bool { return true }

// SettingsLoaded is dispatched after settings are loaded, from the
// repository or the cache.
type SettingsLoaded struct {
	// Settings is a pointer to the loaded settings, such as
	// *GeneralSettings.
	Settings any
	// LoadedFromCache reports whether they came from the cache.
	LoadedFromCache bool
}

// SavingSettings is dispatched before settings are saved. Listeners may
// change the struct Settings points to, to change what's saved.
type SavingSettings struct {
	// Settings is a pointer to the settings being saved.
	Settings any
	// OriginalValues is a pointer to a copy of the settings as the
	// repository held them before the save.
	OriginalValues any
}

// AtDispatch runs the listeners right away, even in a transaction, so their
// changes are saved.
func (SavingSettings) AtDispatch() bool { return true }

// SettingsSaved is dispatched after settings are saved.
type SettingsSaved struct {
	// Settings is a pointer to the saved settings, with locked properties
	// set to the values the repository kept.
	Settings any
}
