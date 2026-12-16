package app_test

import (
	"net/http/httptest"
	"testing"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/app/services/app"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMemoryLibraryUserScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	prev := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = prev; sqlDB.Close() })
	if err := db.AutoMigrate(&core_app.CoreApp{}, &core_memory_library.CoreMemoryLibrary{}, &core_memory_segment.CoreMemorySegment{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&core_app.CoreApp{BaseModel: models.BaseModel{ID: "2"}, WorkspaceId: "1"}).Error; err != nil {
		t.Fatal(err)
	}
	for id, scope := range map[string]string{"3": "memory", "4": "user:11", "5": "user:111"} {
		lib := core_memory_library.CoreMemoryLibrary{
			BaseModel: models.BaseModel{ID: id}, WorkspaceId: "1", AppId: "2",
			Scope: scope, SourceType: "conversation", SourceId: "6",
		}
		if err := db.Create(&lib).Error; err != nil {
			t.Fatal(err)
		}
	}
	seg := core_memory_segment.CoreMemorySegment{
		BaseModel: models.BaseModel{ID: "7"}, WorkspaceId: "1", AppId: "2", LibraryId: "5", Content: "private",
	}
	if err := db.Create(&seg).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("paging.per_page", "10")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/libraries", nil)
	libs, page, err := app.ListAppMemoryLibraries(c, "1", "2", "6", "11")
	if err != nil || page.TotalCount != 2 || len(libs) != 2 || libs[0].ID != "3" || libs[1].ID != "4" {
		t.Fatalf("expected shared library and own private library, got %d rows, total %d, err %v", len(libs), page.TotalCount, err)
	}
	if _, err := app.GetAppMemoryLibrary("1", "2", "3", "11"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.GetAppMemoryLibrary("8", "2", "5", "111"); err != exceptions.ErrAppNotFound {
		t.Fatalf("wrong workspace, got %v", err)
	}
	rows, _, err := app.ListAppMemoryLibrarySegments(c, "1", "2", "5", "111")
	if err != nil || len(rows) != 1 || rows[0].ID != seg.ID {
		t.Fatalf("owner failed to read memory: %v", err)
	}
	denied := func(err error) {
		t.Helper()
		if err != exceptions.ErrMemoryLibraryNotFound {
			t.Fatalf("expected hidden library, got %v", err)
		}
	}
	_, err = app.GetAppMemoryLibrary("1", "2", "5", "")
	denied(err)
	_, _, err = app.ListAppMemoryLibrarySegments(c, "1", "2", "5", "11")
	denied(err)
	_, err = app.CreateAppMemoryLibrarySegment("1", "2", "5", "11", "", "", "added", nil)
	denied(err)
	denied(app.UpdateAppMemoryLibrarySegment("1", "2", "5", "11", seg.ID, new("changed"), nil))
	denied(app.DeleteAppMemoryLibrarySegment("1", "2", "5", "11", seg.ID))
	rows, _, err = app.ListAppMemoryLibrarySegments(c, "1", "2", "5", "111")
	if err != nil || len(rows) != 1 || rows[0].Content != seg.Content {
		t.Fatalf("private segment changed: %v", err)
	}
}
