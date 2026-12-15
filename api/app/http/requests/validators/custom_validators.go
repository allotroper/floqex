package validators

import (
	"github.com/allotroper/floqex/api/library/captcha"
	"github.com/allotroper/floqex/api/library/verify"
)

func ValidateCaptcha(captchaID, captchaAnswer string, errs map[string][]string) map[string][]string {
	if ok := captcha.NewCaptcha().VerifyCaptcha(captchaID, captchaAnswer); !ok {
		errs["captcha_answer"] = append(errs["captcha_answer"], "图片验证码错误")
	}
	return errs
}

func ValidatePasswordConfirm(password, passwordConfirm string, errs map[string][]string) map[string][]string {
	if password != passwordConfirm {
		errs["password_confirm"] = append(errs["password_confirm"], "两次输入密码不匹配！")
	}
	return errs
}

func ValidateVerifyCode(key, answer string, errs map[string][]string) map[string][]string {
	if ok := verify.NewVerifyCode().CheckAnswer(key, answer); !ok {
		errs["verify_code"] = append(errs["verify_code"], "验证码错误")
	}
	return errs
}

func ValidateEmailCode(challenge verify.EmailChallenge, answer string, errs map[string][]string) map[string][]string {
	if len(errs) == 0 && !verify.NewVerifyCode().VerifyEmail(challenge, answer) {
		errs["verify_code"] = append(errs["verify_code"], "邮箱验证码错误或已过期")
	}
	return errs
}
