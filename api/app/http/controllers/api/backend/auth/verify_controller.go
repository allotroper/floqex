package auth

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/captcha"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/verify"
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

	request := requests.VerifyCodePhoneRequest{}
	if ok := requests.Validate(c, &request, requests.VerifyCodePhone); !ok {
		return
	}

	if ok := verify.NewVerifyCode().SendSMS(request.Phone); !ok {
		response.Abort500(c, "发送短信失败")
	} else {
		response.Success(c)
	}
}

func (vc *VerifyCodeController) SendUsingEmail(c *gin.Context) {

	request := requests.VerifyCodeEmailRequest{}
	if ok := requests.Validate(c, &request, requests.VerifyCodeEmail); !ok {
		return
	}

	err := verify.NewVerifyCode().SendEmail(request.Email)
	if err != nil {
		logger.LogIf(err)
		if app.IsProduction() {
			response.Abort500(c, "发送 Email 验证码失败")
		} else {
			response.Abort500(c, "发送 Email 验证码失败: "+err.Error())
		}
	} else {
		response.Success(c)
	}
}
