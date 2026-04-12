package auth

import (
	"errors"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
)

func Attempt(email string, password string) (user.User, error) {
	userModel := user.GetByMulti(email)
	if userModel.ID == "" {
		return user.User{}, errors.New("账号不存在")
	}

	if !userModel.ComparePassword(password) {
		return user.User{}, errors.New("密码错误")
	}

	return userModel, nil
}

func CurrentUser(c *gin.Context) user.User {
	userModel, ok := c.MustGet("current_user").(user.User)
	if !ok {
		logger.LogIf(errors.New("无法获取用户"))
		return user.User{}
	}

	return userModel
}

func CurrentUID(c *gin.Context) string {
	return c.GetString("current_user_id")
}

func CheckUserInWorkspace(c *gin.Context, workspaceId string) bool {
	if workspaceId == "" {
		return false
	}

	if !snowflake.IsSnowflakeID(workspaceId) {
		return false
	}

	userModel := CurrentUser(c)
	if userModel.ID == "" {
		return false
	}

	var count int64
	database.DB.Table("workspace_has_users").
		Where("workspace_id = ? and user_id = ?", workspaceId, userModel.ID).
		Count(&count)

	return count > 0
}
