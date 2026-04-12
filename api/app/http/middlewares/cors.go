package middlewares

import (
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"strings"
	"github.com/allotroper/floqex/api/library/config"
)

func Cors() gin.HandlerFunc {
	cfg := cors.DefaultConfig()
	cfg.AllowOrigins = strings.Split(config.GetString("cors.allow_origins"), ",")
	cfg.AllowMethods = strings.Split(config.GetString("cors.allow_methods"), ",")
	cfg.AllowHeaders = strings.Split(config.GetString("cors.allow_headers"), ",")

	return cors.New(cfg)
}
