package migrations

import (
	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func init() {
	// Keep the saved policy on rollback. Never infer unrestricted access
	// from an empty deployment setting or from a missing database row.
	migrate.AddDB("2026_12_22_000002_add_mcp_domain_policy", func(db *gorm.DB) error {
		if err := db.AutoMigrate(&mcp.DomainPolicy{}); err != nil {
			return err
		}
		return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&mcp.DomainPolicy{ID: 1, Mode: "environment"}).Error
	}, nil)
}
