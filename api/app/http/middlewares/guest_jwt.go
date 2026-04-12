package middlewares

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/jwt"
)

func GuestJWT() gin.HandlerFunc {
	return func(c *gin.Context) {

		if len(c.GetHeader("Authorization")) > 0 {

			_, err := jwt.NewJWT().ParserToken(c)
			if err == nil {
				response.Unauthorized(c, "仅游客身份访问")
				c.Abort()
				return
			}
		}

		c.Next()
	}
}
