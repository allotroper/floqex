package http

import (
	"fmt"
	"sync"
	"github.com/allotroper/floqex/microservice/app/api/routes"
	"github.com/allotroper/floqex/microservice/core"
	"github.com/allotroper/floqex/microservice/library/console"
	"github.com/allotroper/floqex/microservice/library/logger"
)

var once sync.Once

func Run() {
	once.Do(func() {
		Router := routes.Routes()

		port := core.Config().Server.HTTPListenPort
		logger.InfoString("Http", "Listening", "Http Server Listening and serving on :"+port)

		err := Router.Run(":" + port)
		if err != nil {
			logger.ErrorString("Http", "Server Listening", fmt.Sprintf("Server.Serve err: %v", err))
			console.Exit("Unable to start server, error:" + err.Error())
		}
	})
}
