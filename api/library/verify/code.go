package verify

import (
	"bytes"
	"fmt"
	"strings"
	"sync"

	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/mail"
	"github.com/allotroper/floqex/api/library/redis"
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

	code := vc.generateVerifyCode(phone)

	if !app.IsProduction() && strings.HasPrefix(phone, config.GetString("verify.debug_phone_prefix")) {
		return true
	}

	return sms.New().Send(phone, sms.Message{
		Template: config.GetString("sms.aliyun.template_code"),
		Data:     map[string]string{"code": code},
	})
}

func (vc *Code) SendEmail(email string) error {

	code := vc.generateVerifyCode(email)

	if !app.IsProduction() && strings.HasSuffix(email, config.GetString("verify.debug_email_suffix")) {
		return nil
	}

	html, err := mail.RenderHTML("verify_code.html", map[string]any{
		"Subject":       "Email 验证码",
		"Brand":         config.GetString("mail.from.name"),
		"Title":         "Email 验证码",
		"ToName":        "",
		"Action":        "验证",
		"Code":          code,
		"ExpireMinutes": config.GetInt("verify.expire_time"),
		"Footer":        "",
		"Tip":           "",
	})
	if err != nil {
		return fmt.Errorf("render email template failed: %w", err)
	}

	ok := mail.NewMailer().Send(mail.Email{
		From: mail.From{
			Address: config.GetString("mail.from.address"),
			Name:    config.GetString("mail.from.name"),
		},
		To:      []string{email},
		Subject: "Email 验证码",
		HTML:    bytes.NewBufferString(html).Bytes(),
	})
	if !ok {
		return fmt.Errorf("send email failed")
	}

	return nil
}

func (vc *Code) CheckAnswer(key string, answer string) bool {

	logger.DebugJSON("验证码", "检查验证码", map[string]string{key: answer})

	if !app.IsProduction() &&
		(strings.HasSuffix(key, config.GetString("verify.debug_email_suffix")) ||
			strings.HasPrefix(key, config.GetString("verify.debug_phone_prefix"))) {
		return true
	}

	return vc.Store.Verify(key, answer, false)
}

func (vc *Code) generateVerifyCode(key string) string {

	code := helpers.RandomNumber(config.GetInt("verify.code_length"))

	if app.IsLocal() {
		code = config.GetString("verify.debug_code")
	}

	logger.DebugJSON("验证码", "生成验证码", map[string]string{key: code})

	vc.Store.Set(key, code)
	return code
}
