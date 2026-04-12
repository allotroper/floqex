package controllers

import (
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/hash"
	"github.com/gin-gonic/gin"
)

type UsersController struct {
	BaseController
}

func (ctrl *UsersController) CurrentUser(c *gin.Context) {
	userModel := auth.CurrentUser(c)
	response.Data(c, userModel)
}

func (ctrl *UsersController) Index(c *gin.Context) {
	request := requests.Pagination{}
	if ok := requests.Validate(c, &request, requests.PaginationSave); !ok {
		return
	}

	data, pager := user.Paginate(c, 10, map[string]interface{}{}, map[string]interface{}{})
	response.JSON(c, gin.H{
		"data":  data,
		"pager": pager,
	})
}

func (ctrl *UsersController) UpdateProfile(c *gin.Context) {

	request := requests.UserUpdateProfileRequest{}
	if ok := requests.Validate(c, &request, requests.UserUpdateProfile); !ok {
		return
	}

	currentUser := auth.CurrentUser(c)

	result := database.DB.Model(&user.User{}).Where("id = ?", currentUser.ID).Update("name", request.Name)
	if result.Error != nil {
		response.Abort500(c, "更新失败，请稍后尝试")
		return
	}
	if result.RowsAffected > 0 {
		currentUser.Name = request.Name
		response.Updated(c, currentUser)
		return
	}
	response.Abort500(c, "更新失败，请稍后尝试")
}

func (ctrl *UsersController) UpdateEmail(c *gin.Context) {

	request := requests.UserUpdateEmailRequest{}
	if ok := requests.Validate(c, &request, requests.UserUpdateEmail); !ok {
		return
	}

	currentUser := auth.CurrentUser(c)
	result := database.DB.Model(&user.User{}).Where("id = ?", currentUser.ID).Update("email", request.Email)
	if result.Error != nil {
		response.Abort500(c, "更新失败，请稍后尝试")
		return
	}
	if result.RowsAffected > 0 {
		response.Success(c)
	} else {
		response.Abort500(c, "更新失败，请稍后尝试")
	}
}

func (ctrl *UsersController) UpdatePassword(c *gin.Context) {

	request := requests.UserUpdatePasswordRequest{}
	if ok := requests.Validate(c, &request, requests.UserUpdatePassword); !ok {
		return
	}

	currentUser := auth.CurrentUser(c)
	if currentUser.Email == nil || *currentUser.Email == "" {
		response.Unauthorized(c, "当前用户不存在")
		return
	}

	_, err := auth.Attempt(*currentUser.Email, request.Password)
	if err != nil {
		response.Unauthorized(c, "原密码不正确")
	} else {
		hashed := hash.BcryptHash(request.NewPassword)
		result := database.DB.Model(&user.User{}).Where("id = ?", currentUser.ID).Update("password", hashed)
		if result.Error != nil || result.RowsAffected == 0 {
			response.Abort500(c, "更新失败，请稍后尝试")
			return
		}

		response.Success(c)
	}
}
