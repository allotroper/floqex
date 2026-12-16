package dataset_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/dataset"
	_ "github.com/allotroper/floqex/api/app/http/requests/validators"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/extractor"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestUploadPreviewScope(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APPENV_DEEPCORE.DISK_DRIVER", "local")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; conn.Close() })
	if err := db.AutoMigrate(&upload_storage.UploadStorage{}); err != nil {
		t.Fatal(err)
	}
	const workspace = "100000000000001"
	const other = "100000000000002"
	const text = "KT771     导入样本"
	user, hash := "11", "ready"
	if err := os.WriteFile("file.md", []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2"} {
		file := upload_storage.UploadStorage{BaseModel: models.BaseModel{ID: id}, WorkspaceId: workspace, UserId: &user, Type: "datasets",
			UploadFile: extractor.UploadFile{Name: "sample.md", Extension: "md", Path: "file.md", FileSize: int64(len(text))}}
		if id == "1" {
			file.Hash = &hash
		}
		if err := db.Create(&file).Error; err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	router.POST("/:workspace_id/preview", func(c *gin.Context) {
		c.Set("current_user_id", c.GetHeader("X-Test-User"))
		new(controller.DatasetController).IndexPreview(c)
	})
	for _, tc := range []struct {
		name, space, owner, id string
		overlap                int
		want                   int
	}{
		{"other workspace with forged body", other, user, "1", 0, 422},
		{"different uploader", workspace, "12", "1", 0, 422},
		{"unfinished upload", workspace, user, "2", 0, 422},
		{"negative overlap", workspace, user, "1", -1, 422},
		{"invalid overlap", workspace, user, "1", 50, 422},
		{"manual preview", workspace, user, "1", 0, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := fmt.Sprintf(`{"WorkspaceId":"%s","storage_type":"upload_storage","storage_id":"%s","indexing_method":"expensive",
				"process_rule":{"mode":"manual","rules":{"pre_processing_rules":[{"rule":"remove_extra_spaces","enable":true}],
				"segmentation":{"separator":"\n\n","max_tokens":50,"chunk_overlap":%d}}}}`, workspace, tc.id, tc.overlap)
			req := httptest.NewRequest("POST", "/"+tc.space+"/preview", strings.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Test-User", tc.owner)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.want || strings.Contains(rec.Body.String(), "KT771 导入样本") != (tc.want == 200) {
				t.Fatalf("preview status %d, expected %d and correctly scoped content", rec.Code, tc.want)
			}
		})
	}
}
