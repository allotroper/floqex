package requests

import (
	"github.com/allotroper/floqex/api/app/http/requests/validators"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/gin-gonic/gin"

	"github.com/thedevsaddam/govalidator"
)

type UserUpdateProfileRequest struct {
	Name string `valid:"name" json:"name"`
}

func UserUpdateProfile(data interface{}, c *gin.Context) map[string][]string {

	rules := govalidator.MapData{
		"name": []string{"required", "max_cn:20"},
	}

	messages := govalidator.MapData{
		"name": []string{
			"required:用户名为必填项",
			"max_cn:用户名长度不能超过 20",
		},
	}
	return Validation(data, rules, messages)
}

type UserUpdateEmailRequest struct {
	Email      string `json:"email,omitempty" valid:"email"`
	VerifyCode string `json:"verify_code,omitempty" valid:"verify_code"`
}

func UserUpdateEmail(data interface{}, c *gin.Context) map[string][]string {

	currentUser := auth.CurrentUser(c)
	rules := govalidator.MapData{
		"email": []string{
			"required", "min:4",
			"max:30",
			"email",
			"not_exists:users,email," + currentUser.GetStringID(),
		},
		"verify_code": []string{"required", "digits:6"},
	}
	messages := govalidator.MapData{
		"email": []string{
			"required:Email 为必填项",
			"min:Email 长度需大于 4",
			"max:Email 长度需小于 30",
			"email:Email 格式不正确，请提供有效的邮箱地址",
			"not_exists:Email 已被占用",
		},
		"verify_code": []string{
			"required:验证码答案必填",
			"digits:验证码长度必须为 6 位的数字",
		},
	}

	errs := Validation(data, rules, messages)
	_data := data.(*UserUpdateEmailRequest)
	if currentUser.Email != nil && *currentUser.Email == _data.Email {
		errs["email"] = append(errs["email"], "新的 Email 与老 Email 一致")
	}
	challenge := verify.EmailChallenge{
		Email: _data.Email, Purpose: verify.ChangeEmail,
		UserID: currentUser.ID, SessionVersion: currentUser.SessionVersion,
	}
	return validators.ValidateEmailCode(challenge, _data.VerifyCode, errs)
}

type UserUpdatePasswordRequest struct {
	Password           string `valid:"password" json:"password,omitempty"`
	NewPassword        string `valid:"new_password" json:"new_password,omitempty"`
	NewPasswordConfirm string `valid:"new_password_confirm" json:"new_password_confirm,omitempty"`
}

func UserUpdatePassword(data interface{}, c *gin.Context) map[string][]string {
	rules := govalidator.MapData{
		"password":             []string{"required", "min:6"},
		"new_password":         []string{"required", "min:6"},
		"new_password_confirm": []string{"required", "min:6"},
	}
	messages := govalidator.MapData{
		"password": []string{
			"required:密码为必填项",
			"min:密码长度需大于 6",
		},
		"new_password": []string{
			"required:密码为必填项",
			"min:密码长度需大于 6",
		},
		"new_password_confirm": []string{
			"required:确认密码框为必填项",
			"min:确认密码长度需大于 6",
		},
	}

	errs := Validation(data, rules, messages)
	_data := data.(*UserUpdatePasswordRequest)
	errs = validators.ValidatePasswordConfirm(_data.NewPassword, _data.NewPasswordConfirm, errs)

	return errs
}
