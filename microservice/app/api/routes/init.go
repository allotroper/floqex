package routes

import (
	"github.com/allotroper/floqex/microservice/library/app"
	"github.com/gin-gonic/gin"
)

type RouterGroup struct {
	V1Router V1Router
}

func Routes() *gin.Engine {
	Router := gin.New()
	Router.Use(gin.Recovery())

	if app.IsLocal() {
		gin.SetMode(gin.DebugMode)
	} else if app.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	if gin.Mode() == gin.DebugMode {
		Router.Use(gin.Logger())
	}

	group := RouterGroup{}
	PublicGroup := Router.Group("api")
	{
		group.V1Router.InitV1Router(PublicGroup)
	}

	return Router
}
