package middlewares

import (
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/gin-gonic/gin"
)

func GuestJWT() gin.HandlerFunc {
	return func(c *gin.Context) {

		if len(c.GetHeader("Authorization")) > 0 {

			_, err := auth.UserForToken(c)
			if err == nil {
				response.Unauthorized(c, "仅游客身份访问")
				c.Abort()
				return
			}
		}

		c.Next()
	}
}
