package app

import (
	"cmp"
	"errors"
	"strings"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/http/controllers"
	"github.com/allotroper/floqex/api/app/http/requests"
	appRequest "github.com/allotroper/floqex/api/app/http/requests/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/response"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/app"
	workflowSvc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/auth"
	"github.com/gin-gonic/gin"
)

type AppController struct {
	controllers.BaseController
}

func (con *AppController) Show(c *gin.Context) {
	request := appRequest.GetAppPageRequest{}
	if ok := requests.Validate(c, &request, appRequest.GetAppPage); !ok {
		return
	}

	mode := c.Query("mode")
	if mode != "" && mode != core_app.AppModeHarness && mode != core_app.AppModeWorkflow {
		response.ValidationError(c, map[string][]string{"mode": {"智能体类型无效"}})
		return
	}

	sort := c.Query("sort")
	if sort != "" && sort != "created_at" && sort != "updated_at" {
		response.ValidationError(c, map[string][]string{"sort": {"排序方式无效"}})
		return
	}

	apps, pager, err := app.SimplePageApp(c, request.WorkspaceId, auth.CurrentUID(c), core_app.ListOptions{
		Mode: mode, Search: strings.TrimSpace(c.Query("q")), Sort: sort,
	})
	if err != nil {
		response.Abort500(c, "加载智能体列表失败，请稍后重试")
		return
	}
	response.Data(c, gin.H{
		"apps":  apps,
		"pager": pager,
	})
}

func (con *AppController) Detail(c *gin.Context) {
	request := appRequest.ShowAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.ShowApp); !ok {
		return
	}

	appModel, err := app.GetApp(request.WorkspaceId, request.AppId)
	if err != nil || appModel.ID == "" {
		response.Abort404(c)
		return
	}

	response.Data(c, appModel)
}

func (con *AppController) Store(c *gin.Context) {
	request := appRequest.CreateAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.CreateApp); !ok {
		return
	}

	appModel, err := app.CreateApp(request.WorkspaceId, auth.CurrentUser(c),
		request.Name, request.Mode, request.Description, cmp.Or(request.WorkflowTemplate, request.HarnessTemplate))
	if errors.Is(err, exceptions.ErrInvalidWorkflowTemplate) || errors.Is(err, exceptions.ErrInvalidHarnessTemplate) {
		response.Error(c, err)
		return
	}
	if err != nil {
		response.Abort500(c, "创建智能体失败，请稍后重试")
		return
	}

	response.Created(c, appModel)
}

func (con *AppController) Update(c *gin.Context) {
	request := appRequest.UpdateAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.UpdateApp); !ok {
		return
	}

	appModel, err := app.UpdateApp(request.WorkspaceId, request.AppId, request.Name, request.Description, auth.CurrentUID(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Updated(c, appModel)
}

func (con *AppController) Destroy(c *gin.Context) {
	request := appRequest.DeleteAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.DeleteApp); !ok {
		return
	}

	err := app.DeleteApp(request.WorkspaceId, request.AppId, auth.CurrentUID(c))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Success(c)
}

func (con *AppController) ShowRelease(c *gin.Context) {
	request := appRequest.ShowAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.ShowApp); !ok {
		return
	}

	appModel, err := app.GetApp(request.WorkspaceId, request.AppId)
	if err != nil || appModel.ID == "" {
		response.Abort404(c)
		return
	}

	release := core_app_release.GetMulti(map[string]interface{}{
		"workspace_id": request.WorkspaceId,
		"app_id":       request.AppId,
	})
	if appModel.Mode == core_app.AppModeHarness || release.Mode == core_app.AppModeHarness {
		release.OverrideConfigs = nil
	}
	response.Data(c, release)
}

func (con *AppController) Release(c *gin.Context) {
	request := appRequest.ShowAppRequest{}
	if ok := requests.Validate(c, &request, appRequest.ShowApp); !ok {
		return
	}

	appModel, err := app.GetApp(request.WorkspaceId, request.AppId)
	if err != nil || appModel.ID == "" {
		response.Abort404(c)
		return
	}

	switch appModel.Mode {
	case core_app.AppModeHarness:
		con.publishHarness(c)
	case core_app.AppModeWorkflow:
		release, err := workflowSvc.PublishAppWorkflow(appModel, auth.CurrentUID(c))
		if err != nil {
			response.Error(c, err)
			return
		}
		response.Data(c, release, "发布成功")
	default:
		response.Error(c, exceptions.ErrInvalidArgument)
	}
}
