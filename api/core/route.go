package core

import (
	"net/http"
	"strings"
	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/allotroper/floqex/api/routes"

	"github.com/gin-gonic/gin"
)

func SetupRoute(router *gin.Engine) {

	registerGlobalMiddleWare(router)

	routes.RegisterAPIRoutes(router)

	setup404Handler(router)
}

func registerGlobalMiddleWare(router *gin.Engine) {
	router.Use(
		middlewares.Logger(),   // gin.Logger()
		middlewares.Recovery(), //gin.Recovery(),
		middlewares.ForceUserAgent(),
		middlewares.Cors(),
	)
}

func setup404Handler(router *gin.Engine) {
	router.NoRoute(func(c *gin.Context) {
		acceptString := c.Request.Header.Get("Accept")
		if strings.Contains(acceptString, "text/html") {
			c.String(http.StatusNotFound, "404 page not found")
		} else {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{
				"status":  1,
				"message": "Not Found",
				"data":    []string{},
			})
		}
	})
}
