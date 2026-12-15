package migrate

import (
	"database/sql"

	"gorm.io/gorm"
)

type Migration struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement;"`
	Migration string `gorm:"type:varchar(255);not null;unique;"`
	Batch     int
}

type method func(gorm.Migrator, *sql.DB)

var files []File

// AddDB registers migrations that need to persist data on the migration connection.
func AddDB(name string, up func(*gorm.DB) error, down method) {
	files = append(files, File{FileName: name, UpDB: up, Down: down})
}

type File struct {
	UpDB     func(*gorm.DB) error
	Up       method
	Down     method
	FileName string
}

func Add(name string, up method, down method) {
	files = append(files, File{
		FileName: name,
		Up:       up,
		Down:     down,
	})
}

func getFile(name string) File {
	for _, mfile := range files {
		if name == mfile.FileName {
			return mfile
		}
	}
	return File{}
}

func (mfile File) isNotMigrated(migrations []Migration) bool {
	for _, migration := range migrations {
		if migration.Migration == mfile.FileName {
			return false
		}
	}
	return true
}
