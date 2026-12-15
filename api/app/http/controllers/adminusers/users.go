// Package adminusers manages ordinary users behind the administrator login.
package adminusers

import (
	"crypto/rand"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func Register(group *gin.RouterGroup) {
	users := group.Group("/users")
	users.GET("", list)
	users.POST("", create)
	users.PUT("/:id/status", updateStatus)
	users.POST("/:id/reset-password", resetPassword)
}

type listQuery struct {
	Page    int    `form:"page,default=1" binding:"min=1,max=10000000"`
	PerPage int    `form:"per_page,default=20" binding:"min=1,max=100"`
	Keyword string `form:"keyword" binding:"max=255"`
}

type listItem struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Email              *string    `json:"email"`
	Disabled           bool       `json:"disabled"`
	MustChangePassword bool       `json:"must_change_password"`
	CreatedAt          *time.Time `json:"created_at"`
}

func list(c *gin.Context) {
	var q listQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.ValidationError(c, map[string][]string{"query": {"无效的分页或搜索参数"}})
		return
	}
	db := database.DB.Model(&user.User{})
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		db = db.Where("LOWER(name) LIKE ? OR LOWER(email) LIKE ?", like, like)
	}
	var total int64
	items := []listItem{}
	if err := db.Count(&total).Error; err != nil {
		response.Abort500(c, "获取用户数量失败")
		return
	}
	err := db.Select("id, name, email, disabled_at IS NOT NULL AS disabled, must_change_password, created_at").
		Order("id DESC").Offset((q.Page - 1) * q.PerPage).Limit(q.PerPage).Scan(&items).Error
	if err != nil {
		response.Abort500(c, "获取用户列表失败")
		return
	}
	response.Data(c, gin.H{"items": items, "total": total})
}

type PasswordOptions struct {
	Password           *string `json:"password"`
	MustChangePassword bool    `json:"must_change_password"`
}

// Only generated credentials are returned, and only after the transaction commits.
func (o PasswordOptions) credentials(c *gin.Context) (string, gin.H, bool) {
	if o.Password == nil {
		generated := rand.Text()
		return generated, gin.H{"generated_password": generated}, true
	}
	if utf8.RuneCountInString(*o.Password) < 6 || len(*o.Password) > 72 {
		response.ValidationError(c, map[string][]string{"password": {"密码至少 6 个字符且不超过 72 字节"}})
		return "", nil, false
	}
	return *o.Password, gin.H{}, true
}

func create(c *gin.Context) {
	var input struct {
		Name  string `json:"name" binding:"required,alphanum,min=3,max=20"`
		Email string `json:"email" binding:"required,email,min=4,max=30"`
		PasswordOptions
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ValidationError(c, map[string][]string{"user": {"请填写有效的邮箱（4–30 位）和用户名（3–20 位英文或数字）"}})
		return
	}
	password, result, ok := input.credentials(c)
	if !ok {
		return
	}
	var duplicate int64
	if err := database.DB.Model(&user.User{}).Where("name = ? OR email = ?", input.Name, input.Email).Count(&duplicate).Error; err != nil {
		response.Abort500(c, "查询用户失败")
		return
	}
	if duplicate > 0 {
		response.ValidationError(c, map[string][]string{"user": {"用户名或邮箱已被占用"}})
		return
	}
	u := user.User{Name: input.Name, Email: &input.Email, Password: password, MustChangePassword: input.MustChangePassword}
	if err := u.Create(); err != nil {
		response.Abort500(c, "创建用户和工作空间失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	result["id"] = u.ID
	response.Created(c, result)
}

func lookup(c *gin.Context) (user.User, bool) {
	var u user.User
	id := c.Param("id")
	if !snowflake.IsSnowflakeID(id) {
		response.Abort404(c, "用户不存在")
		return u, false
	}
	err := database.DB.Select("id", "session_version").First(&u, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.Abort404(c, "用户不存在")
	} else if err != nil {
		response.Abort500(c, "查询用户失败")
	}
	return u, err == nil
}

func updateStatus(c *gin.Context) {
	var input struct {
		Disabled *bool `json:"disabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ValidationError(c, map[string][]string{"disabled": {"请选择账号状态"}})
		return
	}
	u, ok := lookup(c)
	if !ok {
		return
	}
	updates := map[string]any{"disabled_at": nil}
	if *input.Disabled {
		updates["disabled_at"] = time.Now()
		updates["session_version"] = gorm.Expr("session_version + 1")
	}
	// Re-enabling does not restore earlier login credentials.
	tx := database.DB.Model(&user.User{}).Where("id = ?", u.ID).Updates(updates)
	if tx.Error != nil || tx.RowsAffected == 0 {
		response.Abort500(c, "更新用户状态失败")
		return
	}
	response.Success(c)
}

func resetPassword(c *gin.Context) {
	var input PasswordOptions
	if err := c.ShouldBindJSON(&input); err != nil {
		response.ValidationError(c, map[string][]string{"password": {"无效的密码重置参数"}})
		return
	}
	password, result, ok := input.credentials(c)
	if !ok {
		return
	}
	u, ok := lookup(c)
	if !ok {
		return
	}
	if err := u.UpdatePassword(password, input.MustChangePassword); err != nil {
		response.Abort500(c, "重置密码失败，请刷新后重试")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Data(c, result)
}
