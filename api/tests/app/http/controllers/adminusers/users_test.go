package adminusers_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/controllers/adminusers"
	login "github.com/allotroper/floqex/api/app/http/controllers/auth"
	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	jwtpkg "github.com/golang-jwt/jwt/v5"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setup(t *testing.T) *gin.Engine {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	oldDB := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = oldDB; sqlDB.Close() })
	config.Add("app", func() map[string]any { return map[string]any{"key": "test-user-key", "timezone": "UTC"} })
	config.Add("jwt", func() map[string]any { return map[string]any{"expire_time": 60, "max_refresh_time": 60} })
	config.InitConfig("")
	app.InitTimezone()
	snowflake.InitSnowflakeNode()
	if err := db.Migrator().CreateTable(&workspace.Workspace{}, &user.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().CreateTable(&workspace_has_user.WorkspaceHasUser{}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// This isolated test exercises only the module behind the administrator gate.
	adminusers.Register(r.Group("/admin/v1"))
	ordinary := r.Group("/v1", middlewares.AuthJWT())
	users := new(controllers.UsersController)
	ordinary.GET("/user", users.CurrentUser)
	ordinary.PUT("/user/password", users.UpdatePassword)
	ordinary.POST("/auth/login/refresh-token", new(login.LoginController).RefreshToken)
	ordinary.GET("/workspace", func(c *gin.Context) { c.Status(200) })
	return r
}

func request(t *testing.T, r *gin.Engine, method, path, token, body string, expected int) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != expected {
		t.Fatalf("%s %s: got status %d, expected %d", method, path, rec.Code, expected)
	}
	return rec.Body.String()
}

func TestUserLifecycle(t *testing.T) {
	r := setup(t)
	const base = "/admin/v1/users"
	// 60 bytes is also the length of a bcrypt hash. It must still be hashed.
	password := strings.Repeat("x", 60)
	out := request(t, r, "POST", base, "", `{"name":"Test123","email":"test@example.org","password":"`+password+`","must_change_password":true}`, 201)
	if strings.Contains(out, "password") {
		t.Fatal("manual password returned")
	}
	u := user.GetByEmail("test@example.org")
	if u.ID == "" || u.Password == password || !u.ComparePassword(password) || !u.MustChangePassword {
		t.Fatal("invalid created user")
	}
	var membership workspace_has_user.WorkspaceHasUser
	if err := database.DB.First(&membership, "user_id = ?", u.ID).Error; err != nil || membership.Role != workspace_has_user.RoleOwner {
		t.Fatal("missing workspace ownership", err)
	}
	path := base + "/" + u.ID
	legacy, err := jwtpkg.NewWithClaims(jwtpkg.SigningMethodHS256, jwtpkg.MapClaims{"user_id": u.ID, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString(jwt.NewJWT().SignKey)
	if err != nil {
		t.Fatal(err)
	}
	out = request(t, r, "GET", "/v1/user", legacy, "", 200)
	if !strings.Contains(out, `"must_change_password":true`) || strings.Contains(out, membership.WorkspaceId) {
		t.Fatal("restricted account exposed workspace data")
	}
	request(t, r, "GET", "/v1/workspace", legacy, "", 403)
	request(t, r, "POST", "/v1/auth/login/refresh-token", legacy, "", 403)
	request(t, r, "GET", "/v1/user", "invalid-token", "", 401)
	request(t, r, "PUT", "/v1/user/password", legacy, `{"password":"`+password+`","new_password":"`+password+`","new_password_confirm":"`+password+`"}`, 422)
	request(t, r, "PUT", "/v1/user/password", legacy, `{"password":"`+password+`","new_password":"longer-password","new_password_confirm":"longer-password"}`, 200)
	request(t, r, "GET", "/v1/user", legacy, "", 401)
	u = user.Get(u.ID)
	if u.MustChangePassword || u.SessionVersion != 1 {
		t.Fatal("mandatory change did not end restricted session")
	}
	afterChange := jwt.NewJWT().IssueToken(u.ID, u.Name, u.SessionVersion)
	otherDevice := jwt.NewJWT().IssueToken(u.ID, u.Name, u.SessionVersion)
	if afterChange == otherDevice {
		t.Fatal("separate logins should receive distinct tokens")
	}
	request(t, r, "GET", "/v1/workspace", afterChange, "", 200)
	request(t, r, "GET", "/v1/workspace", otherDevice, "", 200)
	request(t, r, "POST", path+"/reset-password", "", `{"password":""}`, 422)
	out = request(t, r, "POST", path+"/reset-password", "", `{"must_change_password":false}`, 200)
	var reset struct {
		Data struct {
			Password string `json:"generated_password"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &reset); err != nil || reset.Data.Password == "" {
		t.Fatal("missing generated password")
	}
	request(t, r, "GET", "/v1/user", afterChange, "", 401)
	request(t, r, "GET", "/v1/user", otherDevice, "", 401)
	request(t, r, "POST", "/v1/auth/login/refresh-token", afterChange, "", 401)
	u = user.Get(u.ID)
	if u.MustChangePassword || u.SessionVersion != 2 || !u.ComparePassword(reset.Data.Password) {
		t.Fatal("reset failed")
	}
	v1 := jwt.NewJWT().IssueToken(u.ID, u.Name, u.SessionVersion)
	request(t, r, "GET", "/v1/workspace", v1, "", 200)
	request(t, r, "POST", "/v1/auth/login/refresh-token", v1, "", 200)
	request(t, r, "PUT", path+"/status", "", `{"disabled":true}`, 200)
	if _, err := auth.Attempt(*u.Email, reset.Data.Password); err == nil {
		t.Fatal("disabled user logged in")
	}
	request(t, r, "GET", "/v1/workspace", v1, "", 401)
	request(t, r, "POST", "/v1/auth/login/refresh-token", v1, "", 401)
	out = request(t, r, "GET", base+"?keyword=TEST", "", ``, 200)
	if !strings.Contains(out, `"disabled":true`) || !strings.Contains(out, `"total":1`) || strings.Contains(out, u.Password) || strings.Contains(out, "session_version") {
		t.Fatal("unexpected list response", out)
	}
	request(t, r, "PUT", path+"/status", "", `{"disabled":false}`, 200)
	request(t, r, "GET", "/v1/workspace", v1, "", 401)
	request(t, r, "POST", "/v1/auth/login/refresh-token", v1, "", 401)
	if user.Get(u.ID).DisabledAt != nil {
		t.Fatal("failed to re-enable")
	}
}

func TestWorkspaceFailureRollsBackUser(t *testing.T) {
	r := setup(t)
	if err := database.DB.Migrator().DropTable(&workspace_has_user.WorkspaceHasUser{}); err != nil {
		t.Fatal(err)
	}
	out := request(t, r, "POST", "/admin/v1/users", "", `{"name":"NoOwner","email":"noowner@example.org"}`, 500)
	if strings.Contains(out, "generated_password") {
		t.Fatal("returned password before commit")
	}
	for _, model := range []any{&user.User{}, &workspace.Workspace{}} {
		var count int64
		if err := database.DB.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("partial creation", err)
		}
	}
}
