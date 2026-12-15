package requests

import (
	"github.com/allotroper/floqex/api/app/http/requests/validators"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/gin-gonic/gin"
	"github.com/thedevsaddam/govalidator"
)

type ResetByPhoneRequest struct {
	Phone      string `json:"phone,omitempty" valid:"phone"`
	VerifyCode string `json:"verify_code,omitempty" valid:"verify_code"`
	Password   string `valid:"password" json:"password,omitempty"`
}

func ResetByPhone(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"phone":       []string{"required", "digits:11"},
		"verify_code": []string{"required", "digits:6"},
		"password":    []string{"required", "min:6"},
	}
	messages := govalidator.MapData{
		"phone": []string{
			"required:手机号为必填项，参数名称 phone",
			"digits:手机号长度必须为 11 位的数字",
		},
		"verify_code": []string{
			"required:验证码答案必填",
			"digits:验证码长度必须为 6 位的数字",
		},
		"password": []string{
			"required:密码为必填项",
			"min:密码长度需大于 6",
		},
	}

	errs := Validation(data, rules, messages)

	_data := data.(*ResetByPhoneRequest)
	errs = validators.ValidateVerifyCode(_data.Phone, _data.VerifyCode, errs)

	return errs
}

type ResetByEmailRequest struct {
	// Bind the password update to the same session version as the verified code.
	Account    user.User `json:"-"`
	Email      string    `json:"email,omitempty" valid:"email"`
	VerifyCode string    `json:"verify_code,omitempty" valid:"verify_code"`
	Password   string    `valid:"password" json:"password,omitempty"`
}

func ResetByEmail(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"email":       []string{"required", "min:4", "max:30", "email"},
		"verify_code": []string{"required", "digits:6"},
		"password":    []string{"required", "min:6"},
	}
	messages := govalidator.MapData{
		"email": []string{
			"required:Email 为必填项",
			"min:Email 长度需大于 4",
			"max:Email 长度需小于 30",
			"email:Email 格式不正确，请提供有效的邮箱地址",
		},
		"verify_code": []string{
			"required:验证码答案必填",
			"digits:验证码长度必须为 6 位的数字",
		},
		"password": []string{
			"required:密码为必填项",
			"min:密码长度需大于 6",
		},
	}

	errs := Validation(data, rules, messages)

	_data := data.(*ResetByEmailRequest)
	if len(_data.Password) > 72 {
		errs["password"] = append(errs["password"], "密码不能超过 72 字节")
	}
	if len(errs) != 0 {
		return errs
	}
	account := user.GetByEmail(_data.Email)
	if account.ID == "" || account.DisabledAt != nil {
		return map[string][]string{"verify_code": {"邮箱验证码错误或已过期"}}
	}
	_data.Account = account
	challenge := verify.EmailChallenge{
		Email: _data.Email, Purpose: verify.ResetPassword,
		UserID: account.ID, SessionVersion: account.SessionVersion,
	}
	return validators.ValidateEmailCode(challenge, _data.VerifyCode, errs)
}
