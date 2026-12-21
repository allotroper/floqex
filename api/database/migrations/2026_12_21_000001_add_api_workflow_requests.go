package migrations

import (
	"database/sql"

	"github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_21_000001_add_api_workflow_requests", func(db *gorm.DB) error {
		return db.AutoMigrate(&apikey.WorkflowRequest{})
	}, func(m gorm.Migrator, _ *sql.DB) {
		m.DropTable(&apikey.WorkflowRequest{})
	})
}
