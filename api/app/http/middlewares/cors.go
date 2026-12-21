package middlewares

import (
	"strings"

	"github.com/allotroper/floqex/api/library/config"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func Cors() gin.HandlerFunc {
	cfg := cors.DefaultConfig()
	cfg.AllowOrigins = strings.Split(config.GetString("cors.allow_origins"), ",")
	cfg.AllowMethods = strings.Split(config.GetString("cors.allow_methods"), ",")
	cfg.AllowHeaders = strings.Split(config.GetString("cors.allow_headers"), ",")
	cfg.ExposeHeaders = []string{"Content-Disposition"}

	standard := cors.New(cfg)
	// Some browsers require an explicit Authorization entry in the preflight
	// response. Keep the origin policy and the management APIs unchanged.
	if len(cfg.AllowHeaders) != 1 || cfg.AllowHeaders[0] != "*" {
		return standard
	}
	cfg.AllowHeaders = []string{"*", "Authorization", "Content-Type"}
	external := cors.New(cfg)
	return func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/v1/external/") {
			external(c)
			return
		}
		standard(c)
	}
}
