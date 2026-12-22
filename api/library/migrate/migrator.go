package migrate

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/file"
	"os"

	"gorm.io/gorm"
)

type Migrator struct {
	Folder   string
	DB       *gorm.DB
	Migrator gorm.Migrator
}

func New() *Migrator {

	migrator := &Migrator{
		Folder:   "database/migrations/",
		DB:       database.DB,
		Migrator: database.DB.Migrator(),
	}
	return migrator
}

// Existing schema callbacks call AutoMigrate without returning its error.
// Never mark a failed schema change as applied.
type checkedMigrator struct {
	gorm.Migrator
	err error
}

func (m *checkedMigrator) AutoMigrate(values ...any) error {
	if m.err == nil {
		m.err = m.Migrator.AutoMigrate(values...)
	}
	return m.err
}

func (migrator *Migrator) Up() error {
	run := func(db *gorm.DB) error {
		if db.Dialector.Name() == "postgres" {
			// Take the lock before creating or reading migration history.
			if err := db.Exec("SELECT pg_advisory_xact_lock(76194213)").Error; err != nil {
				return err
			}
		}
		if !db.Migrator().HasTable(&Migration{}) {
			if err := db.Migrator().CreateTable(&Migration{}); err != nil {
				return err
			}
		}
		var history []Migration
		if err := db.Order("id ASC").Find(&history).Error; err != nil {
			return err
		}
		batch := 1
		if len(history) > 0 {
			batch = history[len(history)-1].Batch + 1
		}
		for _, f := range migrator.readAllMigrationFiles() {
			if !f.isNotMigrated(history) {
				continue
			}
			console.Warning("migrating " + f.FileName)
			if f.UpDB != nil {
				if err := f.UpDB(db); err != nil {
					return fmt.Errorf("%s: %w", f.FileName, err)
				}
			} else if f.Up != nil {
				m := &checkedMigrator{Migrator: db.Migrator()}
				f.Up(m, database.BasicSQL)
				if m.err != nil {
					return fmt.Errorf("%s: %w", f.FileName, m.err)
				}
			}
			if err := db.Create(&Migration{Migration: f.FileName, Batch: batch}).Error; err != nil {
				return err
			}
		}
		return nil
	}
	if migrator.DB.Dialector.Name() == "mysql" {
		// MySQL DDL commits implicitly. Keep its named lock on one connection.
		return migrator.DB.Connection(func(db *gorm.DB) error {
			// Give each operation a fresh statement on the pinned connection.
			// Otherwise the history query leaks its table into index creation
			// and a subsequent Create can move RELEASE_LOCK back to the pool.
			db = db.Session(&gorm.Session{NewDB: true})
			var locked int
			if err := db.Raw("SELECT GET_LOCK('floqex_migrate', 60)").Scan(&locked).Error; err != nil {
				return err
			}
			if locked != 1 {
				return fmt.Errorf("migration lock timed out")
			}
			defer db.Exec("SELECT RELEASE_LOCK('floqex_migrate')")
			return run(db)
		})
	}
	return migrator.DB.Transaction(run)
}

func (migrator *Migrator) Rollback() {
	lastMigration := Migration{}
	migrator.DB.Order("id DESC").First(&lastMigration)

	var migrations []Migration
	migrator.DB.Where("batch = ?", lastMigration.Batch).Order("id DESC").Find(&migrations)

	if !migrator.rollbackMigrations(migrations) {
		console.Success("[migrations] table is empty, nothing to rollback.")
	}
}

func (migrator *Migrator) rollbackMigrations(migrations []Migration) bool {
	ran := false

	for _, _migration := range migrations {

		console.Warning("rollback " + _migration.Migration)

		mfile := getFile(_migration.Migration)
		if mfile.Down != nil {
			mfile.Down(database.DB.Migrator(), database.BasicSQL)
		}

		ran = true

		migrator.DB.Delete(&_migration)

		console.Success("finish " + mfile.FileName)
	}
	return ran
}

func (migrator *Migrator) Reset() {

	var migrations []Migration

	migrator.DB.Order("id DESC").Find(&migrations)

	if !migrator.rollbackMigrations(migrations) {
		console.Success("[migrations] table is empty, nothing to reset.")
	}
}

func (migrator *Migrator) Refresh() {
	migrator.Reset()
	console.ExitIf(migrator.Up())
}

// Fresh drop database and re-run all migrations
func (migrator *Migrator) Fresh() {
	dbname := database.CurrentDatabase()

	err := database.DeleteAllTables()
	console.ExitIf(err)
	console.Success("clear up database " + dbname)

	console.ExitIf(migrator.Up())
}

func (migrator *Migrator) readAllMigrationFiles() []File {

	files, err := os.ReadDir(migrator.Folder)
	console.ExitIf(err)

	var migrateFiles []File
	for _, f := range files {

		fileName := file.NameWithoutExtension(f.Name())

		mfile := getFile(fileName)

		if len(mfile.FileName) > 0 {
			migrateFiles = append(migrateFiles, mfile)
		}
	}

	return migrateFiles
}
