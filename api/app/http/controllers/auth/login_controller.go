package auth

import (
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/gin-gonic/gin"
)

type LoginController struct {
	controllers.BaseController
}

func (lc *LoginController) LoginByPhone(c *gin.Context) {
	response.Abort404(c)
}

func (lc *LoginController) LoginByPassword(c *gin.Context) {
	request := requests.LoginByPasswordRequest{}
	if ok := requests.Validate(c, &request, requests.LoginByPassword); !ok {
		return
	}

	user, err := auth.Attempt(request.LoginID, request.Password)
	if err != nil {
		response.Unauthorized(c, "账号不存在或密码错误")

	} else {
		token := jwt.NewJWT().IssueToken(user.GetStringID(), user.Name, user.SessionVersion)
		response.Data(c, gin.H{
			"token":                token,
			"must_change_password": user.MustChangePassword,
		})
	}
}

func (lc *LoginController) RefreshToken(c *gin.Context) {

	token, err := jwt.NewJWT().RefreshToken(c)

	if err != nil {
		response.Error(c, err, "令牌刷新失败")
	} else {
		response.Data(c, gin.H{
			"token": token,
		})
	}
}
