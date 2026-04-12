package auth

import (
	"errors"

	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/app"
	"github.com/allotroper/floqex/api/library/captcha"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/verify"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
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
	response.Abort404(c)
}

func (vc *VerifyCodeController) SendUsingEmail(c *gin.Context) {

	request := requests.VerifyCodeEmailRequest{}
	if ok := requests.Validate(c, &request, requests.VerifyCodeEmail); !ok {
		return
	}

	var claimsUserID string
	if claims, err := jwt.NewJWT().ParserToken(c); err == nil && claims != nil {
		claimsUserID = claims.UserID
	}

	var existing user.User
	err := database.DB.Model(&user.User{}).Select("id").Where("email = ?", request.Email).First(&existing).Error
	if err == nil {
		if claimsUserID == "" || existing.GetStringID() != claimsUserID {
			response.ValidationError(c, map[string][]string{
				"email": {"Email 已被占用"},
			})
			return
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		response.Abort500(c, "服务器内部错误，请稍后再试")
		return
	}

	err = verify.NewVerifyCode().SendEmail(request.Email)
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

func (vc *VerifyCodeController) SendUsingWeappPhone(c *gin.Context) {
	response.Abort404(c)
}
