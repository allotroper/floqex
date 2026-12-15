package verify

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/allotroper/floqex/api/app/services/mailsettings"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/redis"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/sms"
)

type Code struct {
	Store Store
}

var once sync.Once
var internalVerifyCode *Code

func NewVerifyCode() *Code {
	once.Do(func() {
		internalVerifyCode = &Code{
			Store: &RedisStore{
				RedisClient: redis.Redis,
				KeyPrefix:   config.GetString("app.name") + ":verify-code:",
			},
		}
	})
	return internalVerifyCode
}

func (vc *Code) SendSMS(phone string) bool {
	code := helpers.RandomNumber(config.GetInt("verify.code_length"))
	ttl := config.GetInt64("verify.expire_time")
	if app.IsLocal() {
		code = config.GetString("verify.debug_code")
		ttl = config.GetInt64("verify.debug_expire_time")
	}
	if !vc.Store.Set(phone, code, time.Duration(ttl)*time.Second) {
		return false
	}
	if !app.IsProduction() && strings.HasPrefix(phone, config.GetString("verify.debug_phone_prefix")) {
		return true
	}
	return sms.New().Send(phone, sms.Message{
		Template: config.GetString("sms.aliyun.template_code"),
		Data:     map[string]string{"code": code},
	})
}

func (vc *Code) CheckAnswer(phone string, answer string) bool {
	if !app.IsProduction() && strings.HasPrefix(phone, config.GetString("verify.debug_phone_prefix")) {
		return true
	}
	return vc.Store.Verify(phone, answer, false)
}

const (
	Signup        = "signup"
	ChangeEmail   = "change_email"
	ResetPassword = "reset_password"
)

type EmailChallenge struct {
	Email          string
	Purpose        string
	UserID         string
	SessionVersion int64
}

func (challenge EmailChallenge) key() string {
	return fmt.Sprintf("email:%s:%s:%d:%s", challenge.Purpose, challenge.UserID,
		challenge.SessionVersion, challenge.Email)
}

func (vc *Code) VerifyEmail(challenge EmailChallenge, answer string) bool {
	return len(answer) == 6 && vc.Store.Verify(challenge.key(), answer, true)
}

// SendEmail is the legacy, registration-only entry point.
func (vc *Code) SendEmail(email string) error {
	settings, err := site.Load(database.DB)
	if err != nil || settings.InitializedAt == nil || !settings.RegistrationEnabled || !settings.EmailVerificationRequired {
		return errors.New("暂不支持发送注册验证码")
	}
	return vc.SendEmailFor(EmailChallenge{Email: email, Purpose: Signup}, settings)
}

func (vc *Code) SendEmailFor(challenge EmailChallenge, settings site.Settings) error {
	sender, err := mailsettings.Resolve(settings)
	if err != nil {
		return err
	}
	return vc.send(challenge, sender)
}

func (vc *Code) send(challenge EmailChallenge, sender mail.Mailer) error {
	action := map[string]string{Signup: "注册", ChangeEmail: "更换邮箱", ResetPassword: "重置密码"}[challenge.Purpose]
	if action == "" || (challenge.Purpose != Signup && challenge.UserID == "") {
		return errors.New("无效的验证码用途")
	}

	// Keep leading zeroes. Local development follows the same verification
	// rules as production, including actual SMTP delivery.
	minutes := expiryMinutes()
	code := helpers.RandomNumber(6)
	html, err := mail.RenderHTML("verify_code.html", map[string]any{
		"Subject":       "邮箱验证码",
		"Brand":         sender.From.Name,
		"Title":         "邮箱验证码",
		"Action":        action,
		"Code":          code,
		"ExpireMinutes": minutes,
	})
	if err != nil {
		return mail.ErrSend
	}
	if err := sender.Send(mail.Email{
		To:      []string{challenge.Email},
		Subject: "邮箱验证码",
		HTML:    []byte(html),
	}); err != nil {
		return err
	}
	// An unsuccessful send must not create a usable code or replace the last
	// successfully delivered code. A successful resend replaces it in one SET.
	if !vc.Store.Set(challenge.key(), code, time.Duration(minutes)*time.Minute) {
		return errors.New("验证码保存失败")
	}
	return nil
}

func expiryMinutes() int64 {
	minutes := config.GetInt64("verify.expire_time")
	if minutes <= 0 {
		return 15
	}
	return minutes
}
