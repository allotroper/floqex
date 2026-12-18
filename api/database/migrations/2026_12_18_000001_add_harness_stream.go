package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_message"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	columns := []struct {
		table any
		field string
	}{
		{&harness.Step{}, "Assignment"},
		{&harness.Step{}, "PublicText"},
		{&plaza_chat_message.PlazaChatMessage{}, "RunID"},
	}
	migrate.AddDB("2026_12_18_000001_add_harness_stream", func(db *gorm.DB) error {
		m := db.Migrator()
		for _, column := range columns {
			if !m.HasColumn(column.table, column.field) {
				if err := m.AddColumn(column.table, column.field); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(m gorm.Migrator, _ *sql.DB) {
		for _, column := range columns {
			m.DropColumn(column.table, column.field)
		}
	})
}
