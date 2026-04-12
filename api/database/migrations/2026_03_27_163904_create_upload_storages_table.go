package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type UploadStorage struct {
		models.BaseModel

		WorkspaceId string  `gorm:"column:workspace_id;index;type:int8;not null"`
		UserId      *string `gorm:"column:user_id;type:int8;nullable"`
		Type        string  `gorm:"column:type;type:varchar(255);not null"`
		Key         *string `gorm:"column:key;type:varchar(255);nullable"`
		UploadId    *string `gorm:"column:upload_id;type:varchar(255);nullable"`
		Hash        *string `gorm:"column:hash;type:varchar(255);index;nullable"`
		Name        string  `gorm:"column:name;type:varchar(255);not null"`
		FileSize    int64   `gorm:"column:file_size;type:int8;not null"`
		Extension   string  `gorm:"column:extension;type:varchar(255);not null"`
		MimeType    *string `gorm:"column:mime_type;type:varchar(255);nullable"`
		Used        bool    `gorm:"column:used;type:bool;default:false;not null"`
		Path        string  `gorm:"column:path;type:varchar(255);not null"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&UploadStorage{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&UploadStorage{})
	}

	migrate.Add("2026_03_27_163904_create_upload_storages_table", up, down)
}
