package auth

import (
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/gin-gonic/gin"
)

type SignupController struct {
	controllers.BaseController
}

func (sc *SignupController) IsPhoneExist(c *gin.Context) {
	response.Abort404(c)
}

func (sc *SignupController) IsEmailExist(c *gin.Context) {
	request := requests.SignupEmailExistRequest{}
	if ok := requests.Validate(c, &request, requests.SignupEmailExist); !ok {
		return
	}
	response.JSON(c, gin.H{
		"exist": user.IsEmailExist(request.Email),
	})
}

func (sc *SignupController) SignupUsingPhone(c *gin.Context) {
	response.Abort404(c)
}

func (sc *SignupController) SignupUsingEmail(c *gin.Context) {

	request := requests.SignupUsingEmailRequest{}
	if ok := requests.Validate(c, &request, requests.SignupUsingEmail); !ok {
		return
	}

	userModel := user.User{
		Name:     request.Name,
		Email:    &request.Email,
		Password: request.Password,
	}
	if err := userModel.Create(); err == nil {
		token := jwt.NewJWT().IssueToken(userModel.GetStringID(), userModel.Name, userModel.SessionVersion)
		response.Data(c, gin.H{
			"token": token,
			"data":  userModel,
		})
	} else {
		response.Abort500(c, "创建用户失败，请稍后尝试~")
	}
}
