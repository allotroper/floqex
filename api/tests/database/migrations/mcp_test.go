package migrations_test

import (
	"testing"

	"github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func migratedMCPDatabase(t *testing.T) (*gorm.DB, *migrate.Migrator) {
	t.Helper()
	migrations.Initialize()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	conn.SetMaxOpenConns(1)
	m := migrate.Migrator{Folder: "../../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	return db, &m
}

func TestMCPDomainPolicyUpgrade(t *testing.T) {
	db, m := migratedMCPDatabase(t)
	var initial mcp.DomainPolicy
	if err := db.Take(&initial, 1).Error; err != nil || initial.Mode != "environment" || initial.Revision != 0 || initial.Hosts != "" {
		t.Fatalf("new installations must inherit the existing deployment setting: %v", err)
	}
	// Simulate reapplying the additive migration after a rollback that
	// retained the administrator's policy, including the inactive list.
	if err := db.Model(&initial).Updates(map[string]any{"mode": "disabled", "hosts": "test.example", "revision": 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("DELETE FROM migrations WHERE migration='2026_12_22_000002_add_mcp_domain_policy'").Error; err != nil {
		t.Fatal(err)
	}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	var saved mcp.DomainPolicy
	if err := db.Take(&saved, 1).Error; err != nil || saved.Mode != "disabled" || saved.Revision != 3 || saved.Hosts != "test.example" {
		t.Fatalf("existing domain policy was lost when upgrading again: %v", err)
	}
}

func TestMCPAPIKeyHeaderUpgrade(t *testing.T) {
	db, m := migratedMCPDatabase(t)
	for _, q := range []string{
		"ALTER TABLE mcp_connections DROP COLUMN api_key_header",
		"DELETE FROM migrations WHERE migration='2026_12_22_000003_add_mcp_api_key_header'",
		"INSERT INTO mcp_connections(id,workspace_id,name,endpoint,auth_mode,service_token,enabled,revision,generation) VALUES(1,10,'Search','https://test.example/mcp','service','sealed',true,7,3)",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"", "x-api-key"} {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
		var c mcp.Connection
		if err := db.Take(&c, 1).Error; err != nil || c.APIKeyHeader != want || c.Generation != 3 || c.Revision != 7 || c.ServiceToken != "sealed" {
			t.Fatalf("credential migration did not preserve the connection: %v", err)
		}
		if want == "" {
			if err := db.Model(&c).Update("api_key_header", "x-api-key").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("DELETE FROM migrations WHERE migration='2026_12_22_000003_add_mcp_api_key_header'").Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMCPGenerationUpgrade(t *testing.T) {
	db, m := migratedMCPDatabase(t)
	// Early installations already recorded add_mcp_catalog with a two-column
	// unique index. A fresh install alone cannot exercise the upgrade.
	for _, q := range []string{
		"DELETE FROM migrations WHERE migration='2026_12_22_000001_upgrade_mcp_generations'",
		"DROP INDEX ux_mcp_tool",
		"ALTER TABLE mcp_tools DROP COLUMN generation",
		"ALTER TABLE mcp_connections DROP COLUMN generation",
		"CREATE UNIQUE INDEX ux_mcp_tool ON mcp_tools (connection_id, name)",
		"INSERT INTO mcp_connections(id,workspace_id,name,endpoint,auth_mode,service_token,enabled,revision) VALUES(1,10,'Search','https://test.example/mcp','service','sealed',true,7)",
		"INSERT INTO mcp_tools(id,connection_id,name,version_id,present) VALUES(2,1,'lookup',3,true)",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
		var count int64
		err := db.Table("mcp_connections c").Joins("JOIN mcp_tools t ON t.connection_id=c.id AND t.generation=c.generation").
			Where("c.id=1 AND c.generation=0 AND c.revision=7 AND c.service_token='sealed' AND t.id=2 AND t.version_id=3 AND t.present").Count(&count).Error
		if err != nil || count != 1 {
			t.Fatalf("legacy MCP catalog not preserved: count=%d, err=%v", count, err)
		}
	}
	tool := mcp.Tool{ID: "4", ConnectionID: "1", Generation: 1, Name: "lookup", VersionID: "5", Present: true}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatalf("new generation cannot reuse a tool name: %v", err)
	}
	tool.ID = "6"
	if err := db.Create(&tool).Error; err == nil {
		t.Fatal("duplicate tool in the same generation was accepted")
	}
}
