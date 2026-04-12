package workspace

import (
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	workspaceRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/workspace"
	"github.com/allotroper/floqex/api/app/http/response"
	modelWorkspace "github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/app/services/workspace"
	"github.com/allotroper/floqex/api/library/auth"

	"github.com/gin-gonic/gin"
)

type WorkspaceController struct {
	controllers.BaseController
}

func (con *WorkspaceController) Store(c *gin.Context) {
	request := workspaceRequest.CreateWorkspaceRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.CreateWorkspace); !ok {
		return
	}

	userModel := auth.CurrentUser(c)

	workspaceModel, err := workspace.CreateWorkspaceWithUser(userModel, request.Name, modelWorkspace.TypeCustom)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Created(c, workspaceModel)
	return
}

func (con *WorkspaceController) Update(c *gin.Context) {
	request := workspaceRequest.UpdateWorkspaceRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.UpdateWorkspace); !ok {
		return
	}

	workspaceModel, err := workspace.UpdateWorkspaceName(request.WorkspaceId, request.Name)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Updated(c, workspaceModel)
	return
}

func (con *WorkspaceController) Destroy(c *gin.Context) {
	request := workspaceRequest.DeleteWorkspaceRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.DeleteWorkspace); !ok {
		return
	}

	err := workspace.DeleteWorkspace(request.WorkspaceId)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
	return
}

// ShowInviteCode 查询当前用户在该工作空间的邀请码，没有则自动创建
func (con *WorkspaceController) ShowInviteCode(c *gin.Context) {
	request := workspaceRequest.ShowInviteCodeRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.ShowInviteCode); !ok {
		return
	}
	userModel := auth.CurrentUser(c)
	inviteCode, err := workspace.GetOrCreateInviteCode(request.WorkspaceId, userModel.ID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, inviteCode)
}

// ShowInviteRecords 查询工作空间的邀请记录
func (con *WorkspaceController) ShowInviteRecords(c *gin.Context) {
	request := workspaceRequest.ShowInviteRecordsRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.ShowInviteRecords); !ok {
		return
	}
	records, err := workspace.ListInviteRecords(request.WorkspaceId)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, gin.H{"invite_records": records})
}

// JoinByCode 通过邀请码加入工作空间
func (con *WorkspaceController) JoinByCode(c *gin.Context) {
	request := workspaceRequest.JoinWorkspaceRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.JoinWorkspace); !ok {
		return
	}
	userModel := auth.CurrentUser(c)
	ws, err := workspace.JoinByInviteCode(request.Code, userModel)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, ws)
}

// ShowMembers 查询工作空间成员列表
func (con *WorkspaceController) ShowMembers(c *gin.Context) {
	request := workspaceRequest.ShowMembersRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.ShowMembers); !ok {
		return
	}

	userModel := auth.CurrentUser(c)
	my := workspace_has_user.GetMulti(map[string]interface{}{
		"workspace_id": request.WorkspaceId,
		"user_id":      userModel.ID,
	})
	myRole := my.Role

	members, pager, err := workspace.PageWorkspaceMembers(c, request.WorkspaceId, request.Name)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Data(c, gin.H{"members": members, "pager": pager, "my_role": myRole})
}

// RemoveMember 移除工作空间某成员（仅管理员可操作）
func (con *WorkspaceController) RemoveMember(c *gin.Context) {
	request := workspaceRequest.RemoveMemberRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.RemoveMember); !ok {
		return
	}
	userModel := auth.CurrentUser(c)
	err := workspace.RemoveMember(request.WorkspaceId, request.UserId, userModel.ID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c)
}

// LeaveWorkspace 退出工作空间（若为管理员则先转让给除自己外最早加入的成员）
func (con *WorkspaceController) LeaveWorkspace(c *gin.Context) {
	request := workspaceRequest.LeaveWorkspaceRequest{}
	if ok := requests.Validate(c, &request, workspaceRequest.LeaveWorkspace); !ok {
		return
	}
	userModel := auth.CurrentUser(c)
	err := workspace.LeaveWorkspace(request.WorkspaceId, userModel.ID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c)
}
