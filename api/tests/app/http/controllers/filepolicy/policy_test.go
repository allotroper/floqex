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

func policyFixture(t *testing.T) (*gorm.DB, func(string, string, string, int) gin.H) {
	t.Helper()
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
	return db, call
}

func TestUploadPolicies(t *testing.T) {
	_, call := policyFixture(t)
	verify := func(data gin.H, rev, limit, chunk int) {
		t.Helper()
		if data["revision"] != float64(rev) || data["max_file_size_mb"] != float64(limit) || data["chunk_size_mb"] != float64(chunk) {
			t.Fatalf("unexpected settings: %v", data)
		}
	}
	if data := call("/system", "", "", 200); data["chat_image_retention_days"] != float64(30) {
		t.Fatal("default retention")
	} else {
		verify(data, 1, 20, 5)
	}
	for _, days := range []string{"-1", "0", "0.5", "null", `"30"`, "9999999999999999999999999"} {
		call("/system", "", `{"revision":1,"max_file_size_mb":20,"chunk_size_mb":5,"chat_image_retention_days":`+days+"}", 422)
	}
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
	const global = `{"revision":1,"max_file_size_mb":100,"chunk_size_mb":20,"chat_image_retention_days":7}`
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
	if data := call("/system", "", "", 200); data["chat_image_retention_days"] != float64(7) {
		t.Fatal("legacy updates reset retention")
	}
	if _, ok := call("/space/1", "11", "", 200)["chat_image_retention_days"]; ok {
		t.Fatal("platform setting leaked to workspace policy")
	}
}

func TestChatImagePolicy(t *testing.T) {
	db, call := policyFixture(t)
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", " 1,1 ")
	check := func(wantSource string, enabled bool, ids string, first, second bool) {
		t.Helper()
		data := call("/system", "", "", 200)
		scope, _ := json.Marshal(data["chat_images_workspaces"])
		if data["chat_images_source"] != wantSource || data["chat_images_enabled"] != enabled || string(scope) != ids {
			t.Fatalf("unexpected policy %v", data)
		}
		for id, want := range map[string]bool{"1": first, "2": second} {
			v := call("/space/"+id, "11", "", 200)
			if v["chat_images_enabled"] != want || v["chat_image_workspace_names"] != nil || v["chat_images_source"] != nil || v["chat_images_workspaces"] != nil || v["chat_image_retention_days"] != nil {
				t.Fatalf("workspace projection %v", v)
			}
		}
	}
	check("environment", true, `["1"]`, true, false)
	const limits = `"max_file_size_mb":20,"chunk_size_mb":5`
	call("/system", "", `{"revision":1,`+limits+`,"chat_image_retention_days":14}`, 200)
	t.Setenv("APPENV_CHAT_IMAGES_WORKSPACES", "2")
	check("environment", true, `["2"]`, false, true)
	for _, fields := range []string{
		`"chat_images_enabled":true`,
		`"chat_images_workspaces":[]`,
		`"chat_images_enabled":"false","chat_images_workspaces":[]`,
		`"chat_images_enabled":null,"chat_images_workspaces":[]`,
		`"chat_images_enabled":true,"chat_images_workspaces":null`,
		`"chat_images_enabled":true,"chat_images_workspaces":[1]`,
		`"chat_images_enabled":true,"chat_images_workspaces":["01"]`,
		`"chat_images_enabled":true,"chat_images_workspaces":["1","1"]`,
		`"chat_images_enabled":true,"chat_images_workspaces":["3"]`,
	} {
		call("/system", "", `{"revision":2,`+limits+","+fields+"}", 422)
	}
	const restrict = `{"revision":2,` + limits + `,"chat_images_enabled":true,"chat_images_workspaces":["1"]}`
	saved := call("/system", "", restrict, 200)
	if saved["chat_image_retention_days"] != float64(14) || saved["chat_images_source"] != "admin" || saved["chat_image_workspace_names"].(map[string]any)["1"] != "workspace 1" {
		t.Fatal("unexpected save", saved)
	}
	call("/system", "", restrict, 409)
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "false")
	check("admin", true, `["1"]`, true, false)
	call("/space/1", "11", `{"revision":0,"system_revision":3,"inherit":true,"chat_images_enabled":false,"chat_images_workspaces":[]}`, 403)
	call("/system", "", `{"revision":3,`+limits+`}`, 200)
	check("admin", true, `["1"]`, true, false)
	// Deleting a selected workspace must not widen access or prevent shutdown.
	if err := db.Exec("DELETE FROM workspaces WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	if v := call("/space/2", "11", "", 200); v["chat_images_enabled"] != false {
		t.Fatal("deleted workspace expanded scope")
	}
	call("/system", "", `{"revision":4,`+limits+`,"chat_images_enabled":false,"chat_images_workspaces":["1"]}`, 200)
	t.Setenv("APPENV_CHAT_IMAGES_ENABLED", "true")
	call("/system", "", `{"revision":5,`+limits+`}`, 200)
	if data := call("/system", "", "", 200); data["chat_images_enabled"] != false || data["chat_images_source"] != "admin" {
		t.Fatal("disabled setting overwritten")
	}
	call("/system", "", `{"revision":6,`+limits+`,"chat_images_enabled":true,"chat_images_workspaces":[]}`, 200)
	if data := call("/system", "", "", 200); data["chat_images_enabled"] != true || data["chat_images_workspaces"] == nil || len(data["chat_images_workspaces"].([]any)) != 0 {
		t.Fatal("all scope must be an empty array")
	}
	if data := call("/space/2", "11", "", 200); data["chat_images_enabled"] != true {
		t.Fatal("did not clear restriction")
	}
}

func TestChatFileLimits(t *testing.T) {
	_, call := policyFixture(t)
	const prefix = `{"revision":1,"max_file_size_mb":20,"chunk_size_mb":5,"file_limits":`
	for _, body := range []string{"null", `{"max_bytes":1,"max_total_bytes":50,"max_files":4}`, `{"max_bytes":20971520,"max_total_bytes":12582912,"max_files":4}`,
		`{"max_bytes":10485760,"max_total_bytes":52428800,"max_files":0}`, `{"max_bytes":10485760,"max_total_bytes":52428800,"max_files":21}`} {
		call("/system", "", prefix+body+"}", 422)
	}
	call("/system", "", prefix+`{"max_bytes":10485760,"max_total_bytes":52428800,"max_files":8}}`, 200)
	call("/system", "", `{"revision":2,"max_file_size_mb":18,"chunk_size_mb":5}`, 200)
	data := call("/space/1", "11", "", 200)
	limits, ok := data["file_limits"].(map[string]any)
	if !ok || limits["max_bytes"] != float64(10<<20) || limits["max_total_bytes"] != float64(50<<20) || limits["max_files"] != float64(8) {
		t.Fatal("workspace did not inherit attachment settings", data)
	}
}
