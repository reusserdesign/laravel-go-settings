// Package migrations creates the settings table, as spatie/laravel-settings'
// create_settings_table migration does, under the name it publishes the
// migration with.
package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Table is the settings table's name unless SETTINGS_DATABASE_TABLE changes
// it.
const Table = "settings"

// All creates the settings table.
var All = For(Table)

// For returns the migrations that create the settings table called table.
func For(table string) []db.Migration {
	return []db.Migration{
		{Name: "2022_12_14_083707_create_settings_table", Run: createSettingsTable(table)},
	}
}

func createSettingsTable(table string) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		return schema.Create(ctx, table, func(table *schema.Blueprint) {
			table.ID()

			table.String("group")
			table.String("name")
			table.Boolean("locked").Default(false)
			table.JSON("payload")

			table.Timestamps()

			table.Unique("group", "name")
		})
	}
}
