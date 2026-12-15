package routes

import (
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/controllers/auth"
	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/gin-gonic/gin"
)

func RegisterAuthRoutes(group *gin.RouterGroup) {

	authGroup := group.Group("/auth")

	authGroup.Use(middlewares.LimitIP("1000-H"))
	{
		lgc := new(auth.LoginController)
		authGroup.POST("/login/password", middlewares.GuestJWT(), lgc.LoginByPassword)
		authGroup.POST("/login/refresh-token", middlewares.AuthJWT(), lgc.RefreshToken)

		pwc := new(auth.PasswordController)
		authGroup.POST("/password-reset/email", middlewares.GuestJWT(), pwc.ResetByEmail)

		suc := new(auth.SignupController)
		authGroup.POST("/signup/email", admin.RequireRegistration, middlewares.GuestJWT(), suc.SignupUsingEmail)
		authGroup.POST("/signup/email/exist", admin.RequireRegistration, middlewares.GuestJWT(), middlewares.LimitPerRoute("60-H"), suc.IsEmailExist)

		vcc := new(auth.VerifyCodeController)
		authGroup.POST("/verify/email", middlewares.LimitPerRoute("20-H"), vcc.SendUsingEmail)
		authGroup.POST("/verify/captcha", middlewares.LimitPerRoute("50-H"), vcc.ShowCaptcha)

		uc := new(controllers.UsersController)

		usersGroup := group.Group("/user")
		{
			usersGroup.GET("", middlewares.AuthJWT(), uc.CurrentUser)
			usersGroup.PUT("", middlewares.AuthJWT(), uc.UpdateProfile)
			usersGroup.PUT("/email", middlewares.AuthJWT(), uc.UpdateEmail)
			usersGroup.PUT("/password", middlewares.AuthJWT(), uc.UpdatePassword)
		}
	}
}
