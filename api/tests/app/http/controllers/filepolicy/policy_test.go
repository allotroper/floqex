package filepolicy_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/filepolicy"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestUploadPolicies(t *testing.T) {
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
	if err := db.AutoMigrate(&file_policy.Policy{}, &workspace.Workspace{}, &workspace_has_user.WorkspaceHasUser{}); err != nil {
		t.Fatal(err)
	}
	add := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	system := file_policy.Default()
	add(&system)
	for _, id := range []string{"1", "2"} {
		add(&workspace.Workspace{BaseModel: models.BaseModel{ID: id}, Name: "workspace " + id})
	}
	for id, role := range map[string]string{"11": "owner", "12": "manager", "13": "member"} {
		add(&workspace_has_user.WorkspaceHasUser{BaseModel: models.BaseModel{ID: id}, WorkspaceId: "1", UserId: id, Role: role})
	}
	add(&workspace_has_user.WorkspaceHasUser{BaseModel: models.BaseModel{ID: "21"}, WorkspaceId: "2", UserId: "11", Role: "member"})
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("X-Test-User")) })
	router.GET("/system", controller.System)
	router.PUT("/system", controller.SaveSystem)
	router.GET("/space/:workspace_id", controller.Workspace)
	router.PUT("/space/:workspace_id", controller.SaveWorkspace)
	call := func(path, user, body string, want int) gin.H {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var response struct {
			Status int
			Data   gin.H
		}
		if want == 200 && (json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Status != 0) {
			t.Fatal("invalid settings response")
		}
		return response.Data
	}
	verify := func(data gin.H, rev, limit, chunk int) {
		t.Helper()
		if data["revision"] != float64(rev) || data["max_file_size_mb"] != float64(limit) || data["chunk_size_mb"] != float64(chunk) {
			t.Fatalf("unexpected settings: %v", data)
		}
	}
	verify(call("/system", "", "", 200), 1, 20, 5)
	for _, body := range []string{
		`{"max_file_size_mb":10,"chunk_size_mb":5}`,
		`{"revision":1,"max_file_size_mb":0,"chunk_size_mb":5}`,
		`{"revision":1,"max_file_size_mb":101,"chunk_size_mb":5}`,
		`{"revision":1,"max_file_size_mb":60,"chunk_size_mb":4}`,
		`{"revision":1,"max_file_size_mb":60,"chunk_size_mb":21}`,
		`{"revision":1,"max_file_size_mb":60,"chunk_size_mb":5.5}`,
	} {
		call("/system", "", body, 422)
	}
	const global = `{"revision":1,"max_file_size_mb":100,"chunk_size_mb":20}`
	verify(call("/system", "", global, 200), 2, 100, 20)
	call("/system", "", global, 409)
	inherited := call("/space/1", "13", "", 200)
	verify(inherited, 0, 100, 20)
	if inherited["can_edit"] != false || inherited["inherit"] != true || inherited["system_revision"] != float64(2) {
		t.Fatal("unexpected member settings")
	}
	const custom = `{"revision":0,"system_revision":2,"inherit":false,"max_file_size_mb":60,"chunk_size_mb":12,"workspace_id":"2","can_edit":true}`
	call("/space/1", "14", "", 403)
	call("/space/1", "13", custom, 403)
	call("/space/2", "11", custom, 403)
	call("/space/1", "11", `{"revision":0,"system_revision":2,"max_file_size_mb":10,"chunk_size_mb":5}`, 422)
	saved := call("/space/1", "11", custom, 200)
	verify(saved, 1, 60, 12)
	if saved["can_edit"] != true || saved["inherit"] != false {
		t.Fatal("unexpected owner settings")
	}
	call("/space/1", "11", custom, 409)
	verify(call("/space/1", "13", "", 200), 1, 60, 12)
	verify(call("/space/2", "11", "", 200), 0, 100, 20)
	verify(call("/system", "", `{"revision":2,"max_file_size_mb":2,"chunk_size_mb":5}`, 200), 3, 2, 5)
	verify(call("/space/1", "11", "", 200), 1, 2, 12)
	verify(call("/space/2", "11", "", 200), 0, 2, 5)
	call("/space/1", "12", `{"revision":1,"system_revision":2,"inherit":true}`, 409)
	call("/space/1", "12", `{"revision":1,"system_revision":3,"inherit":false,"max_file_size_mb":3,"chunk_size_mb":5}`, 422)
	verify(call("/space/1", "12", `{"revision":1,"system_revision":3,"inherit":false,"max_file_size_mb":1,"chunk_size_mb":5}`, 200), 2, 1, 5)
	reset := call("/space/1", "12", `{"revision":2,"system_revision":3,"inherit":true}`, 200)
	verify(reset, 3, 2, 5)
	if reset["inherit"] != true {
		t.Fatal("failed to clear override")
	}
	verify(call("/system", "", `{"revision":3,"max_file_size_mb":30,"chunk_size_mb":10}`, 200), 4, 30, 10)
	verify(call("/space/1", "11", "", 200), 3, 30, 10)
}
