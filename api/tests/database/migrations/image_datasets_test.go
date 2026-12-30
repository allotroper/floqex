package migrations_test

import (
	"os"
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/database/migrations"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestImageDatasetMigration(t *testing.T) {
	migrations.Initialize()
	dialector := sqlite.Open(":memory:")
	if dsn := os.Getenv("FLOQEX_TEST_IMAGE_DATASET_POSTGRES_DSN"); dsn != "" {
		dialector = postgres.Open(dsn)
	}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	m := migrate.Migrator{Folder: "../../../database/migrations", DB: db, Migrator: db.Migrator()}
	if err := m.Up(); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(&core_dataset.ImageIndexJob{}) || !db.Migrator().HasTable(&core_dataset.DatasetImage{}) {
		t.Fatal("fresh install missing image tables")
	}

	for _, q := range []string{
		"DROP TABLE core_dataset_image_index_jobs",
		"DROP TABLE core_dataset_images",
		"ALTER TABLE core_datasets DROP COLUMN dataset_type",
		"ALTER TABLE core_datasets DROP COLUMN image_provider_id",
		"ALTER TABLE core_datasets DROP COLUMN image_model_id",
		"ALTER TABLE core_datasets DROP COLUMN image_profile_fingerprint",
		"INSERT INTO core_datasets (id, workspace_id, user_id, name, provider, model, source, indexing_method) VALUES (1, 2, 3, 'legacy', 'mock', 'mock-text', 'upload_storage', 'expensive')",
		"DELETE FROM migrations WHERE migration = '2026_12_29_000002_image_datasets'",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}

	for range 2 {
		if err := m.Up(); err != nil {
			t.Fatal(err)
		}
	}
	var ds core_dataset.CoreDataset
	if err := db.Where("id = ?", "1").Take(&ds).Error; err != nil {
		t.Fatal(err)
	}
	if ds.DatasetType != core_dataset.DatasetTypeDocument || ds.Name != "legacy" || ds.Model == nil ||
		*ds.Model != "mock-text" || ds.ImageProfileFingerprint != "" {
		t.Fatalf("legacy library changed during migration: %+v", ds)
	}
	if !db.Migrator().HasTable(&core_dataset.DatasetImage{}) ||
		!db.Migrator().HasIndex(&core_dataset.ImageIndexJob{}, "idx_dataset_image_jobs_target") {
		t.Fatal("upgrade missing image table or outbox deduplication index")
	}
}
