package migrations

import (
	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// An empty header preserves legacy Bearer and unauthenticated services.
	// Keep the column on rollback so encrypted keys retain their binding.
	migrate.AddDB("2026_12_22_000003_add_mcp_api_key_header", func(db *gorm.DB) error {
		m := db.Migrator()
		if m.HasColumn(&mcp.Connection{}, "APIKeyHeader") {
			return nil
		}
		return m.AddColumn(&mcp.Connection{}, "APIKeyHeader")
	}, nil)
}
