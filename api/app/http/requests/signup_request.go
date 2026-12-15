package requests

import (
	"github.com/allotroper/floqex/api/app/http/requests/validators"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/helpers"
	"github.com/allotroper/floqex/api/library/site"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/gin-gonic/gin"

	"github.com/thedevsaddam/govalidator"
)

type SignupPhoneExistRequest struct {
	Phone string `json:"phone,omitempty" valid:"phone"`
}

func SignupPhoneExist(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"phone": []string{"required", "digits:11"},
	}
	messages := govalidator.MapData{
		"phone": []string{
			"required:手机号为必填项，参数名称 phone",
			"digits:手机号长度必须为 11 位的数字",
		},
	}
	return Validation(data, rules, messages)
}

type SignupEmailExistRequest struct {
	Email string `json:"email,omitempty" valid:"email"`
}

func SignupEmailExist(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"email": []string{"required", "min:4", "max:30", "email"},
	}
	messages := govalidator.MapData{
		"email": []string{
			"required:Email 为必填项",
			"min:Email 长度需大于 4",
			"max:Email 长度需小于 30",
			"email:Email 格式不正确，请提供有效的邮箱地址",
		},
	}
	return Validation(data, rules, messages)
}

type SignupUsingPhoneRequest struct {
	Phone           string `json:"phone,omitempty" valid:"phone"`
	VerifyCode      string `json:"verify_code,omitempty" valid:"verify_code"`
	Name            string `valid:"name" json:"name"`
	Password        string `valid:"password" json:"password,omitempty"`
	PasswordConfirm string `valid:"password_confirm" json:"password_confirm,omitempty"`
}

func SignupUsingPhone(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"phone":            []string{"required", "digits:11"},
		"name":             []string{"alpha_num", "between:3,20"},
		"password":         []string{"min:6"},
		"password_confirm": []string{},
		"verify_code":      []string{"required", "digits:6"},
	}

	messages := govalidator.MapData{
		"phone": []string{
			"required:手机号为必填项，参数名称 phone",
			"digits:手机号长度必须为 11 位的数字",
		},
		"name": []string{
			"required:用户名为必填项",
			"alpha_num:用户名格式错误，只允许数字和英文",
			"between:用户名长度需在 3~20 之间",
		},
		"password": []string{
			"required:密码为必填项",
			"min:密码长度需大于 6",
		},
		"password_confirm": []string{
			"required:确认密码框为必填项",
		},
		"verify_code": []string{
			"required:验证码答案必填",
			"digits:验证码长度必须为 6 位的数字",
		},
	}

	errs := Validation(data, rules, messages)

	_data := data.(*SignupUsingPhoneRequest)

	if _data.Password != "" {
		errs = validators.ValidatePasswordConfirm(_data.Password, _data.PasswordConfirm, errs)
	} else {
		_data.Password = helpers.RandomString(10)
	}

	if _data.Name == "" {
		_data.Name = "未命名用户 " + helpers.RandomString(6)
	}

	errs = validators.ValidateVerifyCode(_data.Phone, _data.VerifyCode, errs)

	return errs
}

type SignupUsingEmailRequest struct {
	CaptchaID       string `json:"captcha_id,omitempty" valid:"captcha_id"`
	CaptchaAnswer   string `json:"captcha_answer,omitempty" valid:"captcha_answer"`
	Email           string `json:"email,omitempty" valid:"email"`
	VerifyCode      string `json:"verify_code,omitempty" valid:"verify_code"`
	Name            string `valid:"name" json:"name"`
	Password        string `valid:"password" json:"password,omitempty"`
	PasswordConfirm string `valid:"password_confirm" json:"password_confirm,omitempty"`
}

func SignupUsingEmail(data interface{}, c *gin.Context) map[string][]string {
	settings, err := site.Load(database.DB)
	if err != nil {
		return map[string][]string{"registration": {"暂时无法读取注册设置，请稍后重试"}}
	}
	if settings.InitializedAt == nil || !settings.RegistrationEnabled {
		return map[string][]string{"registration": {"系统已关闭公开注册"}}
	}
	request := data.(*SignupUsingEmailRequest)
	if settings.EmailVerificationRequired && request.VerifyCode == "" && request.CaptchaID != "" ||
		!settings.EmailVerificationRequired && request.CaptchaID == "" && request.VerifyCode != "" {
		return map[string][]string{"registration": {"注册设置已变更，请刷新页面后重试"}}
	}
	rules := govalidator.MapData{
		"email":            {"required", "min:4", "max:30", "email", "not_exists:users,email"},
		"name":             {"required", "alpha_num", "between:3,20", "not_exists:users,name"},
		"password":         {"required", "min:6"},
		"password_confirm": {"required"},
	}
	if settings.EmailVerificationRequired {
		rules["verify_code"] = []string{"required", "digits:6"}
	} else {
		rules["captcha_id"] = []string{"required"}
		rules["captcha_answer"] = []string{"required", "digits:6"}
	}

	messages := govalidator.MapData{
		"email": {
			"required:Email 为必填项",
			"min:Email 长度需大于 4",
			"max:Email 长度需小于 30",
			"email:Email 格式不正确，请提供有效的邮箱地址",
			"not_exists:Email 已被占用",
		},
		"name": {
			"required:用户名为必填项",
			"alpha_num:用户名格式错误，只允许数字和英文",
			"between:用户名长度需在 3~20 之间",
			"not_exists:用户名已被占用",
		},
		"password":         {"required:密码为必填项", "min:密码至少需要 6 位"},
		"password_confirm": {"required:确认密码框为必填项"},
		"verify_code":      {"required:请输入邮箱验证码", "digits:邮箱验证码必须为 6 位数字"},
		"captcha_id":       {"required:请刷新图形验证码"},
		"captcha_answer":   {"required:请输入图形验证码", "digits:图形验证码必须为 6 位数字"},
	}

	errs := Validation(data, rules, messages)
	if len(request.Password) > 72 {
		errs["password"] = append(errs["password"], "密码不能超过 72 字节")
	}
	errs = validators.ValidatePasswordConfirm(request.Password, request.PasswordConfirm, errs)
	if len(errs) > 0 {
		return errs
	}
	if settings.EmailVerificationRequired {
		challenge := verify.EmailChallenge{Email: request.Email, Purpose: verify.Signup}
		return validators.ValidateEmailCode(challenge, request.VerifyCode, errs)
	}
	return validators.ValidateCaptcha(request.CaptchaID, request.CaptchaAnswer, errs)
}
