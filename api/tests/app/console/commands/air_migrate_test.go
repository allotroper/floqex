package commands_test

import (
	"testing"

	"github.com/allotroper/floqex/api/app/console/commands"
	"github.com/allotroper/floqex/api/app/models/harnessconfig"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAirReloadMigration(t *testing.T) {
	t.Chdir("../../../..")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	previous, sqlDB := database.DB, database.BasicSQL
	database.DB, database.BasicSQL = db, conn
	t.Cleanup(func() {
		database.DB, database.BasicSQL = previous, sqlDB
		conn.Close()
	})

	t.Setenv("USE_AIR", "false")
	if err := commands.MigrateOnAirReload(); err != nil || db.Migrator().HasTable(&migrate.Migration{}) {
		t.Fatal("regular web startup must not migrate", err)
	}
	t.Setenv("USE_AIR", "true")
	for range 2 {
		if err := commands.MigrateOnAirReload(); err != nil {
			t.Fatal(err)
		}
		if !db.Migrator().HasTable(&harnessconfig.Draft{}) {
			t.Fatal("new API cannot create a Harness draft")
		}
		var n int64
		if err := db.Model(&migrate.Migration{}).Where("migration=?", "2026_12_17_000003_add_harness_config").Count(&n).Error; err != nil || n != 1 {
			t.Fatal("missing or repeated draft migration", err)
		}
		if err := db.Table("admin_accounts").Count(&n).Error; err != nil || n != 0 {
			t.Fatal("hot reload must not bootstrap an administrator", err)
		}
	}

	// A migration failure must be visible to the web startup hook.
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := commands.MigrateOnAirReload(); err == nil {
		t.Fatal("ignored migration failure")
	}
}
