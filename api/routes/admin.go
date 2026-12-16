package routes

import (
	"net/http"

	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/controllers/adminusers"
	"github.com/allotroper/floqex/api/app/http/controllers/filepolicy"
	"github.com/allotroper/floqex/api/app/http/controllers/files"
	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/gin-gonic/gin"
)

func registerAdminRoutes(r *gin.Engine) {
	group := r.Group("/admin/v1", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		c.Next()
	})
	group.POST("/auth/login", middlewares.LimitPerRoute("10-M"), admin.Login)

	group.Use(admin.RequireAdmin)
	group.GET("/auth/me", admin.Me)
	group.POST("/auth/logout", admin.Logout)
	group.PUT("/auth/password", middlewares.LimitPerRoute("10-M"), admin.ChangePassword)

	group.Use(admin.RequirePasswordChanged)
	group.GET("/settings", admin.Settings)
	group.POST("/settings/mail/test", middlewares.LimitPerRoute("10-M"), admin.TestMail)
	group.POST("/setup/complete", admin.SaveSettings(true))

	group.Use(admin.RequireSetup)
	group.PUT("/auth/username", admin.ChangeUsername)
	group.PUT("/settings", admin.SaveSettings(false))
	group.GET("/settings/files", filepolicy.System)
	group.PUT("/settings/files", filepolicy.SaveSystem)
	files.RegisterAdmin(group)
	adminusers.Register(group)
}
