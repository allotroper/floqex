package controllers

import (
	"github.com/allotroper/floqex/api/app/http/requests"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/gin-gonic/gin"
)

type UsersController struct {
	BaseController
}

func (ctrl *UsersController) CurrentUser(c *gin.Context) {
	userModel := auth.CurrentUser(c)
	if userModel.MustChangePassword {
		// Workspaces become available only after changing the temporary password.
		userModel.Workspaces = nil
	}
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

	result := database.DB.Model(&user.User{}).
		Where("id = ? AND session_version = ? AND disabled_at IS NULL", currentUser.ID, currentUser.SessionVersion).
		Update("name", request.Name)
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
	result := database.DB.Model(&user.User{}).
		Where("id = ? AND session_version = ? AND disabled_at IS NULL", currentUser.ID, currentUser.SessionVersion).
		Update("email", request.Email)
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

	if !currentUser.ComparePassword(request.Password) {
		response.ValidationError(c, map[string][]string{"password": {"原密码不正确"}})
		return
	}
	if request.Password == request.NewPassword || len(request.NewPassword) > 72 {
		response.ValidationError(c, map[string][]string{"new_password": {"新密码须与原密码不同，且不能超过 72 字节"}})
		return
	}
	if err := currentUser.UpdatePassword(request.NewPassword, false); err != nil {
		response.Abort500(c, "更新失败，请重新登录后重试")
		return
	}
	response.Success(c)
}
