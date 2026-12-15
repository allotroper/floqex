package middlewares

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/auth"

	"github.com/gin-gonic/gin"
)

func AuthJWT() gin.HandlerFunc {
	return func(c *gin.Context) {

		userModel, err := auth.UserForToken(c)
		if err != nil {
			response.Unauthorized(c, "登录已失效，请重新登录")
			return
		}

		canChangePassword := c.Request.Method == "PUT" && c.FullPath() == "/v1/user/password"
		canReadAccount := c.Request.Method == "GET" && c.FullPath() == "/v1/user"
		if userModel.MustChangePassword && !canReadAccount && !canChangePassword {
			response.Forbidden(c, "请先修改密码")
			return
		}

		c.Set("current_user_id", userModel.GetStringID())
		c.Set("current_user_name", userModel.Name)
		c.Set("current_user", userModel)

		c.Next()
	}
}
