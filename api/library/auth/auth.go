package auth

import (
	"errors"
	"github.com/allotroper/floqex/api/app/models/user"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/jwt"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
)

func Attempt(email string, password string) (user.User, error) {
	userModel := user.GetByMulti(email)
	if userModel.ID == "" || userModel.DisabledAt != nil {
		return user.User{}, errors.New("账号不存在")
	}

	if !userModel.ComparePassword(password) {
		return user.User{}, errors.New("密码错误")
	}

	return userModel, nil
}

// UserForToken also applies account revocation to endpoints with optional authentication.
func UserForToken(c *gin.Context) (user.User, error) {
	claims, err := jwt.NewJWT().ParserToken(c)
	if err != nil {
		return user.User{}, err
	}
	u := user.Get(claims.UserID)
	// Legacy tokens have no session_version. They remain valid only at version zero.
	if u.ID == "" || u.DisabledAt != nil || u.SessionVersion != claims.SessionVersion {
		return user.User{}, jwt.ErrTokenInvalid
	}
	return u, nil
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
