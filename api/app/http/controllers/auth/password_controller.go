package auth

import (
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/gin-gonic/gin"
)

type PasswordController struct {
	controllers.BaseController
}

func (pc *PasswordController) ResetByPhone(c *gin.Context) {
	response.Abort404(c)
}

func (pc *PasswordController) ResetByEmail(c *gin.Context) {
	request := requests.ResetByEmailRequest{}
	if ok := requests.Validate(c, &request, requests.ResetByEmail); !ok {
		return
	}

	// Use the account version bound to the consumed code, never a later reload.
	if err := request.Account.UpdatePassword(request.Password, false); err != nil {
		response.Abort500(c, "重置失败，请重试")
		return
	}
	response.Success(c)
}
