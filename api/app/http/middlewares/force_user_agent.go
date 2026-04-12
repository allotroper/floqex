package middlewares

import (
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/response"
)

func ForceUserAgent() gin.HandlerFunc {
	return func(c *gin.Context) {
		if len(c.Request.Header["User-Agent"]) == 0 {
			response.BadRequest(c, errors.New("User-Agent Header is missing"), "Missing User-Agent Header")
			return
		}

		c.Next()
	}
}
