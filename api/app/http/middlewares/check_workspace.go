package middlewares

import (
	"github.com/gin-gonic/gin"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/library/auth"
)

func CheckWorkspaces() gin.HandlerFunc {

	return func(c *gin.Context) {
		if auth.CheckUserInWorkspace(c, c.Param("workspace_id")) == false {
			response.Abort403(c)
			c.Abort()
			return
		}

		c.Next()
	}
}
