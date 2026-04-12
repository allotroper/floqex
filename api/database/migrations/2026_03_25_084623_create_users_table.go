package migrations

import (
	"database/sql"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/migrate"

	"gorm.io/gorm"
)

func init() {

	type User struct {
		models.BaseModel

		Name     string `gorm:"type:varchar(255);not null"`
		Email    string `gorm:"type:varchar(255);unique;default:null"`
		Password string `gorm:"type:varchar(255)"`

		models.CommonTimestampsField
	}

	up := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.AutoMigrate(&User{})
	}

	down := func(migrator gorm.Migrator, DB *sql.DB) {
		migrator.DropTable(&User{})
	}

	migrate.Add("2026_03_25_084623_create_users_table", up, down)
}
