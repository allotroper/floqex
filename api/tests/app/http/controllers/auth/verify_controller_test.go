package auth_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/http/controllers/auth"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/app/services/mailsettings"
	_ "github.com/allotroper/floqex/api/config"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/captcha"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/redis"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/allotroper/floqex/api/tests/internal/smtptest"
	"github.com/gin-gonic/gin"
	"github.com/mojocn/base64Captcha"
	goredis "github.com/redis/go-redis/v9"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupPolicy(t *testing.T) (*site.Settings, *gin.Engine) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_KEY", rand.Text())
	t.Setenv("VERIFY_CODE_LENGTH", "8") // must never affect email
	t.Setenv("VERIFY_CODE_EXPIRE", "3")
	config.InitConfig("")
	app.InitTimezone()
	snowflake.InitSnowflakeNode()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; sqlDB.Close() })
	if err = db.Migrator().CreateTable(&site.Settings{}, &workspace.Workspace{}, &user.User{}, &workspace_has_user.WorkspaceHasUser{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s := &site.Settings{ID: 1, InitializedAt: &now, MailSource: mailsettings.Disabled}
	if err := db.Create(s).Error; err != nil {
		t.Fatal(err)
	}
	image := captcha.NewCaptcha().Base64Captcha
	original := image.Store
	image.Store = base64Captcha.NewMemoryStore(100, time.Minute)
	t.Cleanup(func() { image.Store = original })
	r := gin.New()
	r.POST("/verify", new(auth.VerifyCodeController).SendUsingEmail)
	r.POST("/signup", new(auth.SignupController).SignupUsingEmail)
	r.POST("/reset", new(auth.PasswordController).ResetByEmail)
	return s, r
}

func post(t *testing.T, r *gin.Engine, path, token string, params map[string]string, status int, code string) {
	t.Helper()
	if err := captcha.NewCaptcha().Base64Captcha.Store.Set("image-id", "012345"); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(params)
	req := httptest.NewRequest("POST", path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var result struct{ Code string }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != status || result.Code != code {
		t.Fatalf("POST %s returned HTTP %d code %q, expected HTTP %d code %q", path, w.Code, result.Code, status, code)
	}
}

func TestRegistrationPolicy(t *testing.T) {
	s, r := setupPolicy(t)
	data := map[string]string{"email": "visitor@example.org", "captcha_id": "image-id", "captcha_answer": "012345", "purpose": verify.Signup}
	post(t, r, "/verify", "", data, 403, "REGISTRATION_CLOSED")
	s.RegistrationEnabled, s.EmailVerificationRequired = true, true
	if err := database.DB.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	post(t, r, "/verify", "", data, 422, "MAIL_NOT_CONFIGURED")
	data["name"], data["password"], data["password_confirm"] = "Visitor", "example1", "example1"
	post(t, r, "/signup", "", data, 422, "")
	s.EmailVerificationRequired = false
	if err := database.DB.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	post(t, r, "/verify", "", data, 409, "VERIFICATION_NOT_REQUIRED")
	data["captcha_answer"] = "654321"
	post(t, r, "/signup", "", data, 422, "")
	data["captcha_answer"] = "012345"
	post(t, r, "/signup", "", data, 200, "")
	u := user.GetByEmail(data["email"])
	if u.ID == "" {
		t.Fatal("registration without email verification failed")
	}
	s.RegistrationEnabled = false
	if err := database.DB.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	data["purpose"] = verify.ResetPassword
	post(t, r, "/verify", "", data, 422, "MAIL_NOT_CONFIGURED")
	data["purpose"], data["email"] = verify.ChangeEmail, "new@example.org"
	post(t, r, "/verify", "", data, 401, "")
	token := jwt.NewJWT().IssueToken(u.ID, u.Name, u.SessionVersion)
	post(t, r, "/verify", token, data, 422, "MAIL_NOT_CONFIGURED")
	if err := database.DB.Model(&user.User{}).Where("id = ?", u.ID).Update("session_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	post(t, r, "/verify", token, data, 401, "")
}

// Run against an isolated local Redis by setting FLOQEX_TEST_REDIS_ADDR.
func TestMailRegistrationRedis(t *testing.T) {
	addr := os.Getenv("FLOQEX_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set FLOQEX_TEST_REDIS_ADDR to an isolated local Redis")
	}
	s, r := setupPolicy(t)
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	defer client.Close()
	ctx := context.Background()
	prefix := "mail-test:" + rand.Text() + ":"
	vc := verify.NewVerifyCode()
	old := vc.Store
	vc.Store = &verify.RedisStore{RedisClient: &redis.RedisClient{Client: client, Context: ctx}, KeyPrefix: prefix}
	defer func() { vc.Store = old }()
	smtp := smtptest.Capture(t)
	s.RegistrationEnabled, s.EmailVerificationRequired = true, true
	if err := mailsettings.Apply(s, mailsettings.Input{Source: mailsettings.Database, Host: "127.0.0.1", Port: smtp.Port, FromAddress: "from@example.org"}); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	data := map[string]string{"email": "mail@example.org", "captcha_id": "image-id", "captcha_answer": "012345", "purpose": verify.Signup}
	send := func(token string) string {
		t.Helper()
		post(t, r, "/verify", token, data, 200, "")
		msg, body := smtp.Receive(t)
		if !strings.Contains(msg.Header.Get("From"), s.FromAddress) || !strings.Contains(string(body), "3 分钟") {
			t.Fatal("incorrect sender or lifetime")
		}
		match := regexp.MustCompile(`>\s*([0-9]{6})\s*</div>`).FindSubmatch(body)
		if match == nil {
			t.Fatal("email missing six-digit code")
		}
		return string(match[1])
	}
	first := send("")
	key := prefix + "email:signup::0:" + data["email"]
	defer client.Del(ctx, key)
	if ttl := client.TTL(ctx, key).Val(); ttl < 179*time.Second || ttl > 180*time.Second {
		t.Fatalf("wrong TTL %s", ttl)
	}
	second := send("")
	challenge := verify.EmailChallenge{Email: data["email"], Purpose: verify.Signup}
	if first != second && vc.VerifyEmail(challenge, first) {
		t.Fatal("previous code valid after resend")
	}
	if err := client.Expire(ctx, key, 0).Err(); err != nil {
		t.Fatal(err)
	}
	if vc.VerifyEmail(challenge, second) {
		t.Fatal("expired code accepted")
	}
	code := send("")
	data = map[string]string{"email": data["email"], "verify_code": code, "name": "Example", "password": "example2", "password_confirm": "example2"}
	post(t, r, "/signup", "", data, 200, "")
	if vc.VerifyEmail(challenge, code) {
		t.Fatal("replayed code accepted")
	}
	u := user.GetByEmail(data["email"])
	if u.ID == "" {
		t.Fatal("verified signup failed")
	}
	token := jwt.NewJWT().IssueToken(u.ID, u.Name, u.SessionVersion)
	s.RegistrationEnabled = false
	if err := database.DB.Save(s).Error; err != nil {
		t.Fatal(err)
	}
	data = map[string]string{"email": "next@example.org", "captcha_id": "image-id", "captcha_answer": "012345", "purpose": verify.ChangeEmail}
	code = send(token)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("current_user", u)
	if errs := requests.UserUpdateEmail(&requests.UserUpdateEmailRequest{Email: data["email"], VerifyCode: code}, c); len(errs) > 0 {
		t.Fatal("change email failed when signup closed")
	}

	data["email"], data["purpose"] = *u.Email, verify.ResetPassword
	code = send("")
	post(t, r, "/reset", "", map[string]string{"email": *u.Email, "verify_code": code, "password": "changed-password"}, 200, "")
	if user.GetByEmail(*u.Email).SessionVersion != u.SessionVersion+1 {
		t.Fatal("reset password did not revoke earlier sessions")
	}
}

func TestSMTPSourceSelection(t *testing.T) {
	t.Chdir(t.TempDir())
	envSMTP := smtptest.Capture(t)
	dbSMTP := smtptest.Capture(t)
	for _, name := range []string{"MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME"} {
		t.Setenv("APPENV_"+name, "")
	}
	t.Setenv("MAIL_HOST", "127.0.0.1")
	t.Setenv("MAIL_PORT", strconv.Itoa(envSMTP.Port))
	t.Setenv("MAIL_USERNAME", "")
	t.Setenv("MAIL_PASSWORD", "")
	t.Setenv("MAIL_FROM_ADDRESS", "env@example.org")
	t.Setenv("MAIL_FROM_NAME", "environment")
	config.InitConfig("")
	s := site.Settings{MailSource: mailsettings.Environment}
	check := func(smtp *smtptest.Server, from string) {
		t.Helper()
		if err := mailsettings.Test(s, "test@example.org"); err != nil {
			t.Fatal(err)
		}
		msg, _ := smtp.Receive(t)
		if !strings.Contains(msg.Header.Get("From"), from) {
			t.Fatal("wrong test mail sender")
		}
	}
	check(envSMTP, "env@example.org")
	if err := mailsettings.Apply(&s, mailsettings.Input{Source: mailsettings.Database, Host: "127.0.0.1", Port: dbSMTP.Port, FromAddress: "db@example.org"}); err != nil {
		t.Fatal(err)
	}
	check(dbSMTP, "db@example.org")
	if err := mailsettings.Apply(&s, mailsettings.Input{Source: mailsettings.Disabled}); err != nil {
		t.Fatal(err)
	}
	if err := mailsettings.Test(s, "test@example.org"); err != mailsettings.ErrNotConfigured {
		t.Fatal("disabled mail unexpectedly sent")
	}
	if err := mailsettings.Apply(&s, mailsettings.Input{Source: mailsettings.Environment}); err != nil {
		t.Fatal(err)
	}
	check(envSMTP, "env@example.org")
}
