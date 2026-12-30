package migrations

import (
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/library/migrate"
	"gorm.io/gorm"
)

func init() {
	migrate.AddDB("2026_12_29_000002_image_datasets", func(db *gorm.DB) error {
		for _, column := range []string{"DatasetType", "ImageProviderID", "ImageModelID", "ImageProfileFingerprint"} {
			if !db.Migrator().HasColumn(&core_dataset.CoreDataset{}, column) {
				if err := db.Migrator().AddColumn(&core_dataset.CoreDataset{}, column); err != nil {
					return err
				}
			}
		}
		return db.AutoMigrate(&core_dataset.DatasetImage{}, &core_dataset.ImageIndexJob{})
	}, nil)
}
