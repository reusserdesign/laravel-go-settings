package settings

import (
	"errors"
	"fmt"
	"strings"
)

// MissingSettingsError is returned when the repository lacks properties of a
// settings class that has no default for them, while loading or saving it.
type MissingSettingsError struct {
	// Class is the settings type's name.
	Class string
	// Properties are the missing properties.
	Properties []string
	// Operation is loading, saving or loading fake.
	Operation string
}

func (e *MissingSettingsError) Error() string {
	return fmt.Sprintf("Tried %s settings '%s', and the following properties were missing: %s", e.Operation, e.Class, strings.Join(e.Properties, ", "))
}

// ErrInvalidSettingName is returned by a settings migration for a property
// that isn't written as group.name.
var ErrInvalidSettingName = errors.New("settings: a setting should be formatted as group.name")

// SettingAlreadyExistsError is returned by a settings migration that adds or
// renames to a property that exists.
type SettingAlreadyExistsError struct {
	Property string
	// From is the property being renamed, or empty when adding.
	From string
}

func (e *SettingAlreadyExistsError) Error() string {
	if e.From != "" {
		return fmt.Sprintf("Could not rename setting %s to %s because it already exists", e.From, e.Property)
	}

	return fmt.Sprintf("Could not create setting %s because it already exists", e.Property)
}

// SettingDoesNotExistError is returned by a settings migration that changes a
// property that doesn't exist.
type SettingDoesNotExistError struct {
	Property string
	// Operation is deleting, editing or renaming.
	Operation string
	// To is the new name when renaming.
	To string
}

func (e *SettingDoesNotExistError) Error() string {
	switch e.Operation {
	case "renaming":
		return fmt.Sprintf("Could not rename setting %s to %s because it does not exist", e.Property, e.To)
	case "deleting":
		return fmt.Sprintf("Could not delete setting %s because it does not exist", e.Property)
	}

	return fmt.Sprintf("Could not edit setting %s because it does not exist", e.Property)
}
