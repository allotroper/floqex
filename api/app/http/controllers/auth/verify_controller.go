package auth

import (
	"errors"
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/app/services/mailsettings"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/captcha"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type VerifyCodeController struct {
	controllers.BaseController
}

func (vc *VerifyCodeController) ShowCaptcha(c *gin.Context) {
	id, b64s, _, err := captcha.NewCaptcha().GenerateCaptcha()
	logger.LogIf(err)
	response.Data(c, gin.H{
		"captcha_id":    id,
		"captcha_image": b64s,
	})
}

func (vc *VerifyCodeController) SendUsingPhone(c *gin.Context) {
	response.Abort404(c)
}

func (vc *VerifyCodeController) SendUsingEmail(c *gin.Context) {
	var request requests.VerifyCodeEmailRequest
	if !requests.Validate(c, &request, requests.VerifyCodeEmail) {
		return
	}
	settings, err := site.Load(database.DB)
	if err != nil {
		response.Abort500(c, "暂时无法读取系统设置，请稍后重试")
		return
	}

	// Older clients omit purpose. Signed-in users were changing their email,
	// while public requests came from the signup form.
	if request.Purpose == "" {
		request.Purpose = verify.Signup
		if c.GetHeader("Authorization") != "" {
			request.Purpose = verify.ChangeEmail
		}
	}
	challenge := verify.EmailChallenge{Email: request.Email, Purpose: request.Purpose}
	switch request.Purpose {
	case verify.Signup:
		if !settings.RegistrationEnabled {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"status": 1, "code": "REGISTRATION_CLOSED", "message": "系统已关闭公开注册"})
			return
		}
		if !settings.EmailVerificationRequired {
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": 1, "code": "VERIFICATION_NOT_REQUIRED", "message": "注册无需邮箱验证，请刷新页面后重试"})
			return
		}
	case verify.ChangeEmail:
		current, err := auth.UserForToken(c)
		if err != nil {
			response.Unauthorized(c, "请先登录")
			return
		}
		if current.MustChangePassword {
			response.Forbidden(c, "请先修改密码")
			return
		}
		challenge.UserID, challenge.SessionVersion = current.ID, current.SessionVersion
	case verify.ResetPassword:
		// Password recovery requires a registered email, even when signup is closed.
	default:
		response.ValidationError(c, map[string][]string{"purpose": {"无效的验证码用途"}})
		return
	}

	var existing user.User
	err = database.DB.Select("id", "disabled_at", "session_version").Where("email = ?", request.Email).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.Abort500(c)
		return
	}
	if request.Purpose == verify.ResetPassword {
		if existing.ID == "" || existing.DisabledAt != nil {
			// Do not disclose whether an email has an active account.
			response.Success(c)
			return
		}
		challenge.UserID, challenge.SessionVersion = existing.ID, existing.SessionVersion
	} else if existing.ID != "" {
		response.ValidationError(c, map[string][]string{"email": {"Email 已被占用"}})
		return
	}

	err = verify.NewVerifyCode().SendEmailFor(challenge, settings)
	switch {
	case errors.Is(err, mailsettings.ErrNotConfigured):
		c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{"status": 1, "code": "MAIL_NOT_CONFIGURED", "message": err.Error()})
	case err != nil:
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"status": 1, "code": "MAIL_SEND_FAILED", "message": "发送邮箱验证码失败，请稍后重试"})
	default:
		response.Success(c)
	}
}

func (vc *VerifyCodeController) SendUsingWeappPhone(c *gin.Context) {
	response.Abort404(c)
}
