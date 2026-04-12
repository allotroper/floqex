package migrate

import (
	"fmt"
	"os"
	"github.com/allotroper/floqex/api/library/console"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/file"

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
	migrator.createMigrationsTable()

	return migrator
}

func (migrator *Migrator) createMigrationsTable() {

	migration := Migration{}

	if !migrator.Migrator.HasTable(&migration) {
		err := migrator.Migrator.CreateTable(&migration)
		if err != nil {
			fmt.Println(err.Error())
		}
	}
}

func (migrator *Migrator) Up() {

	migrateFiles := migrator.readAllMigrationFiles()

	batch := migrator.getBatch()

	var migrations []Migration
	migrator.DB.Find(&migrations)

	ran := false

	for _, mfile := range migrateFiles {
		if mfile.isNotMigrated(migrations) {
			migrator.runUpMigration(mfile, batch)
			ran = true
		}
	}

	if !ran {
		console.Success("database is up to date.")
	}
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
	migrator.Up()
}

// Fresh drop database and re-run all migrations
func (migrator *Migrator) Fresh() {
	dbname := database.CurrentDatabase()

	err := database.DeleteAllTables()
	console.ExitIf(err)
	console.Success("clear up database " + dbname)

	migrator.createMigrationsTable()
	console.Success("[migrations] table created.")

	migrator.Up()
}

func (migrator *Migrator) getBatch() int {

	batch := 1

	lastMigration := Migration{}
	migrator.DB.Order("id DESC").First(&lastMigration)

	if lastMigration.ID > 0 {
		batch = lastMigration.Batch + 1
	}
	return batch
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

func (migrator *Migrator) runUpMigration(mfile File, batch int) {

	if mfile.Up != nil {
		console.Warning("migrating " + mfile.FileName)
		mfile.Up(database.DB.Migrator(), database.BasicSQL)
		console.Success("migrated " + mfile.FileName)
	}

	err := migrator.DB.Create(&Migration{Migration: mfile.FileName, Batch: batch}).Error
	console.ExitIf(err)
}
