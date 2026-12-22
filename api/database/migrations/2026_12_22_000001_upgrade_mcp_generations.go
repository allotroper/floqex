package migrations

import (
	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	// Different generations can reuse a tool name. Restoring the old index
	// after that point would require discarding catalog history.
	migrate.AddDB("2026_12_22_000001_upgrade_mcp_generations", upgradeMCPGenerations, nil)
}

func upgradeMCPGenerations(db *gorm.DB) error {
	m := db.Migrator()
	// The first generation of a connection and its existing tools is zero.
	for _, table := range []string{"mcp_connections", "mcp_tools"} {
		if !m.HasColumn(table, "generation") {
			if err := db.Exec("ALTER TABLE " + table + " ADD COLUMN generation BIGINT NOT NULL DEFAULT 0").Error; err != nil {
				return err
			}
		}
	}
	// AutoMigrate cannot replace an existing index with the same name.
	const index = "ux_mcp_tool"
	if m.HasIndex(&mcp.Tool{}, index) {
		if db.Dialector.Name() == "mysql" {
			// MySQL commits DDL implicitly. Keep both changes in one statement.
			return db.Exec("ALTER TABLE mcp_tools DROP INDEX ux_mcp_tool, ADD UNIQUE INDEX ux_mcp_tool (connection_id, generation, name)").Error
		}
		if err := m.DropIndex(&mcp.Tool{}, index); err != nil {
			return err
		}
	}
	return m.CreateIndex(&mcp.Tool{}, index)
}
