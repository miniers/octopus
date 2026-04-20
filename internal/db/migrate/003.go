package migrate

import (
	"fmt"

	"gorm.io/gorm"
)

func init() {
	RegisterAfterAutoMigration(Migration{
		Version: 3,
		Up:      addGroupItemResultAndRetryColumns,
	})
}

// 003: add retry config and latest result fields to group_items
func addGroupItemResultAndRetryColumns(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("db is nil")
	}

	migrator := db.Migrator()
	table := "group_items"

	columns := []struct {
		name string
		def  string
	}{
		{name: "retry_count", def: "INTEGER NOT NULL DEFAULT 0"},
		{name: "retry_interval", def: "INTEGER NOT NULL DEFAULT 0"},
		{name: "latest_status", def: "VARCHAR(32)"},
		{name: "latest_error", def: "TEXT"},
		{name: "latest_delay", def: "INTEGER NOT NULL DEFAULT 0"},
		{name: "latest_source", def: "VARCHAR(32)"},
		{name: "latest_observed_at", def: "BIGINT NOT NULL DEFAULT 0"},
	}

	for _, column := range columns {
		if migrator.HasColumn(table, column.name) {
			continue
		}
		if err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column.name, column.def)).Error; err != nil {
			return fmt.Errorf("failed to add %s.%s: %w", table, column.name, err)
		}
	}

	return nil
}
