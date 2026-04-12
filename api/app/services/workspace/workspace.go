package workspace

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/user"
	modelWorkspace "github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/app/models/workspace_invite_code"
	"github.com/allotroper/floqex/api/app/models/workspace_invite_record"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/allotroper/floqex/api/library/paginator"

	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"

	"gorm.io/gorm"
)

const inviteCodeLength = 8
const inviteCodeChars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

var ErrWorkspaceNotFound = errors.New("工作空间不存在")
var ErrInviteCodeNotFound = errors.New("邀请码不存在或已失效")
var ErrInviteCodeExpired = errors.New("邀请码已过期")
var ErrInviteCodeMaxUsesReached = errors.New("邀请码已达到使用上限")
var ErrAlreadyInWorkspace = errors.New("您已在该工作空间中")
var ErrNotManager = errors.New("仅拥有者或管理员可执行此操作")
var ErrMemberNotFound = errors.New("该成员不在工作空间中")
var ErrCannotRemoveSelf = errors.New("不能移除自己，请使用退出工作空间")
var ErrCannotLeaveOnlyManager = errors.New("无法退出，请先转让权限或删除工作空间")

func CreateWorkspaceWithUser(owner user.User, name string, workspaceType string) (modelWorkspace.Workspace, error) {
	if owner.ID == "" {
		return modelWorkspace.Workspace{}, exceptions.ErrInvalidArgument
	}

	var ws modelWorkspace.Workspace

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		ws = modelWorkspace.Workspace{
			BaseModel: models.BaseModel{},
			Name:      name,
			Type:      workspaceType,
		}

		if err := tx.Create(&ws).Error; err != nil {
			return err
		}

		wsh := workspace_has_user.WorkspaceHasUser{
			WorkspaceId: ws.ID,
			UserId:      owner.ID,
			Role:        workspace_has_user.RoleOwner,
			InvitedBy:   nil,
		}

		if err := tx.Create(&wsh).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		logger.ErrorString("Workspace", "CreateWorkspaceWithUser", fmt.Sprintf("owner_id: %s, name: %s, type: %s, error: %v", owner.ID, name, workspaceType, err))
		return modelWorkspace.Workspace{}, err
	}

	return ws, nil
}

func UpdateWorkspaceName(id string, name string) (modelWorkspace.Workspace, error) {
	if id == "" {
		return modelWorkspace.Workspace{}, exceptions.ErrInvalidArgument
	}

	workspace := modelWorkspace.Get(id)
	if workspace.ID == "" {
		logger.ErrorString("Workspace", "UpdateWorkspaceName", fmt.Sprintf("id: %s, error: %v", id, ErrWorkspaceNotFound))
		return modelWorkspace.Workspace{}, ErrWorkspaceNotFound
	}

	workspace.Name = name
	affected := workspace.Save()
	if affected == 0 {
		logger.ErrorString("Workspace", "UpdateWorkspaceName", fmt.Sprintf("id: %s, args: %v, error: %v", id, map[string]interface{}{"name": name}, ErrWorkspaceNotFound))
		return modelWorkspace.Workspace{}, ErrWorkspaceNotFound
	}

	return workspace, nil
}

func DeleteWorkspace(id string) error {
	if id == "" {
		return exceptions.ErrInvalidArgument
	}

	workspace := modelWorkspace.Get(id)
	if workspace.ID == "" {
		logger.ErrorString("Workspace", "DeleteWorkspace", fmt.Sprintf("id: %s, error: %v", id, ErrWorkspaceNotFound))
		return ErrWorkspaceNotFound
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("workspace_id = ?", workspace.ID).Delete(&workspace_has_user.WorkspaceHasUser{}).Error; err != nil {
			return err
		}

		if err := tx.Delete(&workspace).Error; err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		logger.ErrorString("Workspace", "DeleteWorkspace", fmt.Sprintf("id: %s, error: %v", id, err))
		return err
	}

	return nil
}

// generateInviteCode 生成唯一邀请码（字母数字，避免易混淆字符）
func generateInviteCode() string {
	b := make([]byte, inviteCodeLength)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(inviteCodeChars))))
		b[i] = inviteCodeChars[n.Int64()]
	}
	return string(b)
}

// GetOrCreateInviteCode 查询当前用户在该工作空间的邀请码，没有则自动创建
func GetOrCreateInviteCode(workspaceId, userId string) (workspace_invite_code.WorkspaceInviteCode, error) {
	if workspaceId == "" || userId == "" {
		return workspace_invite_code.WorkspaceInviteCode{}, exceptions.ErrInvalidArgument
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return workspace_invite_code.WorkspaceInviteCode{}, ErrWorkspaceNotFound
	}
	code := workspace_invite_code.GetByWorkspaceAndCreator(workspaceId, userId)
	if code.ID != "" {
		return code, nil
	}
	// 生成不重复的 code
	var newCode string
	for i := 0; i < 5; i++ {
		newCode = generateInviteCode()
		if workspace_invite_code.GetByCode(newCode).ID == "" {
			break
		}
	}
	if newCode == "" {
		return workspace_invite_code.WorkspaceInviteCode{}, exceptions.ErrUnexcepted
	}
	code = workspace_invite_code.WorkspaceInviteCode{
		BaseModel:   models.BaseModel{},
		WorkspaceId: workspaceId,
		Code:        newCode,
		CreatedBy:   userId,
		ExpiredAt:   nil,
		MaxUses:     0,
		UsedCount:   0,
	}
	code.Create()
	return code, nil
}

type WorkspaceInviteRecordInfo struct {
	workspace_invite_record.WorkspaceInviteRecord
	InviterEmail string `json:"inviter_email"`
	InviteeEmail string `json:"invitee_email"`
}

// ListInviteRecords 查询工作空间的邀请记录
func ListInviteRecords(workspaceId string) ([]WorkspaceInviteRecordInfo, error) {
	if workspaceId == "" {
		return nil, exceptions.ErrInvalidArgument
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return nil, ErrWorkspaceNotFound
	}
	records := workspace_invite_record.ListByWorkspace(workspaceId)
	ids := make([]string, 0, len(records)*2)
	for _, r := range records {
		ids = append(ids, r.InviterId, r.InviteeId)
	}
	emails := user.MapEmailsByIDs(ids)
	out := make([]WorkspaceInviteRecordInfo, len(records))
	for i, r := range records {
		out[i] = WorkspaceInviteRecordInfo{
			WorkspaceInviteRecord: r,
			InviterEmail:          emails[r.InviterId],
			InviteeEmail:          emails[r.InviteeId],
		}
	}
	return out, nil
}

// JoinByInviteCode 通过邀请码加入工作空间
func JoinByInviteCode(codeStr string, currentUser user.User) (modelWorkspace.Workspace, error) {
	if codeStr == "" || currentUser.ID == "" {
		return modelWorkspace.Workspace{}, exceptions.ErrInvalidArgument
	}
	code := workspace_invite_code.GetByCode(codeStr)
	if code.ID == "" {
		return modelWorkspace.Workspace{}, ErrInviteCodeNotFound
	}
	if code.ExpiredAt != nil && code.ExpiredAt.Before(time.Now()) {
		return modelWorkspace.Workspace{}, ErrInviteCodeExpired
	}
	if code.MaxUses > 0 && code.UsedCount >= code.MaxUses {
		return modelWorkspace.Workspace{}, ErrInviteCodeMaxUsesReached
	}
	ws := modelWorkspace.Get(code.WorkspaceId)
	if ws.ID == "" {
		return modelWorkspace.Workspace{}, ErrWorkspaceNotFound
	}
	// 是否已在工作空间中
	existing := workspace_has_user.GetMulti(map[string]interface{}{
		"workspace_id": code.WorkspaceId,
		"user_id":      currentUser.ID,
	})
	if existing.ID != "" {
		return modelWorkspace.Workspace{}, ErrAlreadyInWorkspace
	}
	invitedBy := code.CreatedBy
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		wsh := workspace_has_user.WorkspaceHasUser{
			WorkspaceId: code.WorkspaceId,
			UserId:      currentUser.ID,
			Role:        workspace_has_user.RoleMember,
			InvitedBy:   &invitedBy,
		}
		if err := tx.Create(&wsh).Error; err != nil {
			return err
		}
		record := workspace_invite_record.WorkspaceInviteRecord{
			WorkspaceId:  code.WorkspaceId,
			InviteCodeId: code.ID,
			InviterId:    code.CreatedBy,
			InviteeId:    currentUser.ID,
			Status:       workspace_invite_record.StatusAccepted,
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		code.UsedCount++
		if err := tx.Model(&code).Update("used_count", code.UsedCount).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		logger.ErrorString("Workspace", "JoinByInviteCode", fmt.Sprintf("code: %s, user_id: %s, error: %v", codeStr, currentUser.ID, err))
		return modelWorkspace.Workspace{}, err
	}
	return ws, nil
}

// WorkspaceMemberInfo 工作空间成员展示信息
type WorkspaceMemberInfo struct {
	UserId   string     `json:"user_id"`
	Name     string     `json:"name"`
	Email    *string    `json:"email,omitempty"`
	Role     string     `json:"role"`
	JoinedAt *time.Time `json:"joined_at,omitempty"`
}

// PageWorkspaceMembers 分页查询工作空间成员（最多每页10个，可按名称搜索）
func PageWorkspaceMembers(c *gin.Context, workspaceId string, name string) ([]WorkspaceMemberInfo, paginator.Paging, error) {
	if workspaceId == "" {
		return nil, paginator.Paging{}, exceptions.ErrInvalidArgument
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return nil, paginator.Paging{}, ErrWorkspaceNotFound
	}

	// page / per_page（per_page 最大 10）
	page := 1
	if p := c.Query("page"); p != "" {
		if v := cast.ToInt(p); v > 0 {
			page = v
		}
	}
	perPage := 10
	if pp := c.Query("per_page"); pp != "" {
		if v := cast.ToInt(pp); v > 0 && v <= 10 {
			perPage = v
		}
	}
	offset := (page - 1) * perPage

	db := database.DB.
		Table("workspace_has_users as wsh").
		Select("wsh.user_id as user_id, u.name as name, u.email as email, wsh.role as role, wsh.created_at as joined_at").
		Joins("join users u on u.id = wsh.user_id").
		Where("wsh.workspace_id = ?", workspaceId)

	if name != "" {
		db = db.Where("u.name like ?", "%"+name+"%")
	}

	var members []WorkspaceMemberInfo
	var total int64
	if err := db.Count(&total).Error; err != nil {
		logger.LogIf(err)
		return nil, paginator.Paging{}, exceptions.ErrUnexcepted
	}

	if err := db.
		Order("wsh.created_at asc").
		Limit(perPage).
		Offset(offset).
		Find(&members).
		Error; err != nil {
		logger.LogIf(err)
		return nil, paginator.Paging{}, exceptions.ErrUnexcepted
	}

	totalPage := 0
	if total > 0 {
		totalPage = int(math.Ceil(float64(total) / float64(perPage)))
	}

	return members, paginator.Paging{
		CurrentPage: page,
		PerPage:     perPage,
		TotalPage:   totalPage,
		TotalCount:  total,
	}, nil
}

// ListWorkspaceMembers 查询工作空间成员列表
func ListWorkspaceMembers(workspaceId string) ([]WorkspaceMemberInfo, error) {
	if workspaceId == "" {
		return nil, exceptions.ErrInvalidArgument
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return nil, ErrWorkspaceNotFound
	}
	list := workspace_has_user.ListByWorkspace(workspaceId)
	result := make([]WorkspaceMemberInfo, 0, len(list))
	for _, wsh := range list {
		u := user.Get(wsh.UserId)
		result = append(result, WorkspaceMemberInfo{
			UserId:   wsh.UserId,
			Name:     u.Name,
			Email:    u.Email,
			Role:     wsh.Role,
			JoinedAt: wsh.CreatedAt,
		})
	}
	return result, nil
}

// RemoveMember 从工作空间移除某成员（仅管理员可操作，不能移除自己）
func RemoveMember(workspaceId, memberUserId, operatorUserId string) error {
	if workspaceId == "" || memberUserId == "" || operatorUserId == "" {
		return exceptions.ErrInvalidArgument
	}
	if memberUserId == operatorUserId {
		return ErrCannotRemoveSelf
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return ErrWorkspaceNotFound
	}
	operator := workspace_has_user.GetMulti(map[string]interface{}{
		"workspace_id": workspaceId,
		"user_id":      operatorUserId,
	})
	if operator.ID == "" {
		return ErrWorkspaceNotFound
	}
	if operator.Role != workspace_has_user.RoleAdmin && operator.Role != workspace_has_user.RoleOwner {
		return ErrNotManager
	}
	target := workspace_has_user.GetMulti(map[string]interface{}{
		"workspace_id": workspaceId,
		"user_id":      memberUserId,
	})
	if target.ID == "" {
		return ErrMemberNotFound
	}
	affected := target.Delete()
	if affected == 0 {
		return ErrMemberNotFound
	}
	return nil
}

// LeaveWorkspace 当前用户退出工作空间；若为 manager 则先转让给除自己外最早加入的成员
func LeaveWorkspace(workspaceId, userId string) error {
	if workspaceId == "" || userId == "" {
		return exceptions.ErrInvalidArgument
	}
	ws := modelWorkspace.Get(workspaceId)
	if ws.ID == "" {
		return ErrWorkspaceNotFound
	}
	self := workspace_has_user.GetMulti(map[string]interface{}{
		"workspace_id": workspaceId,
		"user_id":      userId,
	})
	if self.ID == "" {
		return ErrMemberNotFound
	}
	if self.Role == workspace_has_user.RoleAdmin || self.Role == workspace_has_user.RoleOwner {
		// 找出除自己外最早加入的一名成员，转让权限（owner/manager）
		all := workspace_has_user.ListByWorkspace(workspaceId)
		var nextAdmin *workspace_has_user.WorkspaceHasUser
		for i := range all {
			if all[i].UserId != userId {
				nextAdmin = &all[i]
				break
			}
		}
		if nextAdmin == nil {
			return ErrCannotLeaveOnlyManager
		}
		roleToTransfer := self.Role
		err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(nextAdmin).Update("role", roleToTransfer).Error; err != nil {
				return err
			}
			if err := tx.Delete(&self).Error; err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			logger.ErrorString("Workspace", "LeaveWorkspace", fmt.Sprintf("workspace_id: %s, user_id: %s, error: %v", workspaceId, userId, err))
			return err
		}
		return nil
	}
	affected := self.Delete()
	if affected == 0 {
		return ErrMemberNotFound
	}
	return nil
}
