package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/services/mailsettings"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/gin-gonic/gin"
)

// The public frontend never receives SMTP or administrator information.
func publicSettings(c *gin.Context) (site.Settings, bool) {
	var s site.Settings
	err := database.DB.Select("initialized_at", "registration_enabled", "email_verification_required").First(&s, 1).Error
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "SETTINGS_UNAVAILABLE", "暂时无法读取系统设置，请稍后重试")
		return s, false
	}
	return s, true
}

func Bootstrap(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	s, ok := publicSettings(c)
	if !ok {
		return
	}
	ready := s.InitializedAt != nil
	response.Data(c, gin.H{"initialized": ready, "registration_enabled": ready && s.RegistrationEnabled,
		"email_verification_required": ready && s.EmailVerificationRequired})
}

// Check the persisted state on the server even if an old client bypasses the UI.
func RequirePublicSite(c *gin.Context) {
	s, ok := publicSettings(c)
	if !ok {
		return
	}
	if s.InitializedAt == nil {
		fail(c, http.StatusForbidden, "SETUP_REQUIRED", "系统尚未完成初始化")
		return
	}
	c.Set(settingsKey, s)
	c.Next()
}

func RequireRegistration(c *gin.Context) {
	if !c.MustGet(settingsKey).(site.Settings).RegistrationEnabled {
		fail(c, http.StatusForbidden, "REGISTRATION_CLOSED", "系统已关闭公开注册")
		return
	}
	c.Next()
}

func settingsData(c *gin.Context, s site.Settings) {
	response.Data(c, gin.H{
		"initialized":                 s.InitializedAt != nil,
		"revision":                    s.Revision,
		"registration_enabled":        s.RegistrationEnabled,
		"email_verification_required": s.EmailVerificationRequired,
		"server":                      gin.H{"url": s.ServerURL, "api_prefix": s.APIPrefix},
		"mail":                        mailsettings.Public(s),
	})
}

func Settings(c *gin.Context) {
	settingsData(c, c.MustGet(settingsKey).(site.Settings))
}

type settingsRequest struct {
	Revision                  int64               `json:"revision"`
	RegistrationEnabled       *bool               `json:"registration_enabled"`
	EmailVerificationRequired *bool               `json:"email_verification_required"`
	Server                    json.RawMessage     `json:"server"`
	Mail                      *mailsettings.Input `json:"mail"`
}

func SaveSettings(setup bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		s := c.MustGet(settingsKey).(site.Settings)
		if setup && s.InitializedAt != nil {
			fail(c, 409, "SETUP_COMPLETE", "系统已经完成初始化，请在系统设置中修改")
			return
		}
		var req settingsRequest
		if c.ShouldBindJSON(&req) != nil || req.RegistrationEnabled == nil || req.EmailVerificationRequired == nil {
			fail(c, 422, "INVALID_SETTINGS", "请确认注册和邮箱验证选项")
			return
		}
		if s.Revision != req.Revision {
			conflict(c)
			return
		}
		// Older clients omit server. Only an explicit empty URL restores automatic mode.
		if req.Server != nil {
			var server struct {
				URL       *string `json:"url"`
				APIPrefix *string `json:"api_prefix"`
			}
			if json.Unmarshal(req.Server, &server) != nil || server.URL == nil || server.APIPrefix == nil {
				fail(c, 422, "INVALID_SERVER_SETTINGS", "请同时提供服务器地址和 API 前缀")
				return
			}
			if err := s.SetServer(*server.URL, *server.APIPrefix); err != nil {
				fail(c, 422, "INVALID_SERVER_SETTINGS", err.Error())
				return
			}
		}
		if req.Mail != nil {
			if err := mailsettings.Apply(&s, *req.Mail); err != nil {
				mailError(c, err)
				return
			}
		}
		s.RegistrationEnabled = *req.RegistrationEnabled
		s.EmailVerificationRequired = *req.EmailVerificationRequired
		if setup {
			now := time.Now()
			s.InitializedAt = &now
		}
		// Commit the policy, credentials and initialization marker in one
		// compare-and-swap. Select explicitly to persist false and cleared fields.
		s.Revision++
		result := database.DB.Model(&site.Settings{}).Where("id = ? AND revision = ?", s.ID, req.Revision).
			Select("*").Omit("id", "install_origin").Updates(&s)
		if result.Error != nil {
			response.Abort500(c, "设置保存失败，请重试")
			return
		}
		if result.RowsAffected != 1 {
			conflict(c)
			return
		}
		settingsData(c, s)
	}
}

func conflict(c *gin.Context) {
	fail(c, http.StatusConflict, "SETTINGS_CONFLICT", "设置已被更新，请刷新后重试")
}

func mailError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, mailsettings.ErrNotConfigured):
		fail(c, 422, "MAIL_NOT_CONFIGURED", "未配置 MAIL")
	case errors.Is(err, mail.ErrSend):
		fail(c, http.StatusBadGateway, "MAIL_SEND_FAILED", mail.ErrSend.Error())
	default:
		fail(c, 422, "INVALID_MAIL_SETTINGS", err.Error())
	}
}

func TestMail(c *gin.Context) {
	var req struct {
		To   string              `json:"to"`
		Mail *mailsettings.Input `json:"mail"`
	}
	if c.ShouldBindJSON(&req) != nil {
		fail(c, 422, "INVALID_REQUEST", "请检查测试邮件参数")
		return
	}
	s := c.MustGet(settingsKey).(site.Settings)
	if req.Mail != nil {
		if err := mailsettings.Apply(&s, *req.Mail); err != nil {
			mailError(c, err)
			return
		}
	}
	if err := mailsettings.Test(s, req.To); err != nil {
		mailError(c, err)
		return
	}
	response.Success(c)
}
