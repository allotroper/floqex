// Package admin implements site management with a separate credential store.
// Nothing here accepts a public user's JWT or a workspace role.
package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	accountKey  = "admin.account"
	settingsKey = "admin.settings"
	digestKey   = "admin.digest"
)

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"status": 1, "code": code, "message": message})
}

func identity(c *gin.Context, a site.AdminAccount, s site.Settings, token string) {
	data := gin.H{"username": a.Username, "must_change_password": a.MustChangePassword, "initialized": s.InitializedAt != nil}
	if token != "" {
		data["token"] = token
	}
	response.Data(c, data)
}

func validUsername(username string) bool {
	return username != "" && utf8.ValidString(username) && utf8.RuneCountInString(username) <= 64 &&
		strings.IndexFunc(username, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) == -1
}

func Login(c *gin.Context) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if c.ShouldBindJSON(&input) != nil || len(input.Password) > 72 {
		response.Unauthorized(c, "账号或密码错误")
		return
	}
	username := strings.TrimSpace(input.Username)
	if !validUsername(username) {
		response.Unauthorized(c, "账号或密码错误")
		return
	}
	db := database.DB
	var account site.AdminAccount
	err := db.Where("username = ?", username).First(&account).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.Abort500(c)
		return
	}
	if err != nil || account.Username != username || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(input.Password)) != nil {
		response.Unauthorized(c, "账号或密码错误")
		return
	}
	s, err := site.Load(db)
	if err != nil {
		response.Abort500(c)
		return
	}
	var token string
	err = db.Transaction(func(tx *gorm.DB) error {
		var issueErr error
		token, issueErr = site.IssueSession(tx, account)
		return issueErr
	})
	if err != nil {
		sessionError(c, err)
		return
	}
	identity(c, account, s, token)
}

func sessionError(c *gin.Context, err error) {
	if errors.Is(err, site.ErrStaleSession) || errors.Is(err, gorm.ErrRecordNotFound) {
		response.Unauthorized(c, site.ErrStaleSession.Error())
		return
	}
	response.Abort500(c)
}

func RequireAdmin(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || token == "" {
		response.Unauthorized(c, "请登录管理后台")
		return
	}
	digest := site.SessionDigest(token)
	account, err := site.Authenticate(database.DB, digest)
	if err != nil {
		sessionError(c, err)
		return
	}
	s, err := site.Load(database.DB)
	if err != nil {
		response.Abort500(c)
		return
	}
	c.Set(accountKey, account)
	c.Set(settingsKey, s)
	c.Set(digestKey, digest)
	c.Next()
}

// CurrentID only reads the site administrator authenticated by RequireAdmin.
func CurrentID(c *gin.Context) string {
	v, _ := c.Get(accountKey)
	a, ok := v.(site.AdminAccount)
	if !ok || a.ID == 0 {
		return ""
	}
	return strconv.FormatUint(a.ID, 10)
}

func RequirePasswordChanged(c *gin.Context) {
	if c.MustGet(accountKey).(site.AdminAccount).MustChangePassword {
		fail(c, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "请先修改管理员密码")
		return
	}
	c.Next()
}

func RequireSetup(c *gin.Context) {
	if c.MustGet(settingsKey).(site.Settings).InitializedAt == nil {
		fail(c, http.StatusForbidden, "SETUP_REQUIRED", "系统尚未完成初始化")
		return
	}
	c.Next()
}

func Me(c *gin.Context) {
	identity(c, c.MustGet(accountKey).(site.AdminAccount), c.MustGet(settingsKey).(site.Settings), "")
}

func ChangeUsername(c *gin.Context) {
	var input struct {
		Username string `json:"username"`
	}
	if c.ShouldBindJSON(&input) != nil || !validUsername(strings.TrimSpace(input.Username)) {
		fail(c, 422, "INVALID_USERNAME", "用户名需为 1 到 64 个字符，不能包含空白或不可见字符")
		return
	}
	username := strings.TrimSpace(input.Username)
	a := c.MustGet(accountKey).(site.AdminAccount)
	if err := site.ChangeUsername(database.DB, a, username); err != nil {
		if errors.Is(err, site.ErrAdminChanged) {
			fail(c, http.StatusConflict, "ADMIN_CHANGED", err.Error())
		} else {
			response.Abort500(c)
		}
		return
	}
	a.Username = username
	identity(c, a, c.MustGet(settingsKey).(site.Settings), "")
}

func Logout(c *gin.Context) {
	if err := database.DB.Where("digest = ?", c.GetString(digestKey)).Delete(&site.AdminSession{}).Error; err != nil {
		response.Abort500(c)
		return
	}
	response.Success(c)
}

func ChangePassword(c *gin.Context) {
	var input struct {
		Password string `json:"password"`
		New      string `json:"new_password"`
		Confirm  string `json:"new_password_confirm"`
	}
	if c.ShouldBindJSON(&input) != nil || utf8.RuneCountInString(input.New) < 8 || len(input.New) > 72 || input.New != input.Confirm || input.Password == input.New {
		fail(c, 422, "INVALID_PASSWORD", "新密码须与原密码不同，至少 8 个字符、最多 72 字节，且两次输入一致")
		return
	}
	a := c.MustGet(accountKey).(site.AdminAccount)
	if len(input.Password) > 72 || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(input.Password)) != nil {
		fail(c, 422, "INVALID_PASSWORD", "原密码不正确")
		return
	}
	token, err := site.ChangePassword(database.DB, a, input.New, false)
	if err != nil {
		sessionError(c, err)
		return
	}
	a.MustChangePassword = false
	identity(c, a, c.MustGet(settingsKey).(site.Settings), token)
}
