package harness

import (
	"context"
	"errors"
	"fmt"
	"slices"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/filetools"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"gorm.io/gorm"
)

var errFileToolsUnsupported = errors.New("当前模型不支持文件工具调用，请为该角色切换支持工具调用的模型")

func (a *agentState) usedSteps() int {
	return a.Steps + a.ImageCalls + a.FileCalls
}

func (a *agentState) currentFileIDs() []string {
	if len(a.CurrentFiles) != 0 {
		return a.CurrentFiles
	}
	return a.CurrentDocuments
}

func (a *agentState) fileHistoryConfigured() bool {
	return a.Config.RootRole.AllowFileHistory ||
		slices.ContainsFunc(a.Config.Roles, func(r cfg.Role) bool { return r.AllowFileHistory })
}

func (a *agentState) prepareFiles(ctx context.Context, db *gorm.DB, r model.Run, session model.AgentSession, task string, role cfg.Role, req *llm.Request) (map[string]bool, error) {
	count := len(a.currentFileIDs())
	current := role.ReceivesFiles() && count != 0
	run := agentImages(r, &session)
	run.RoleID = role.ID
	// FileAccess checks the live policy for discovery and new pins. Keep
	// resolving references already pinned to this task across approval waits.
	history := role.AllowFileHistory && r.Origin != model.OriginDebug && run.ConversationID != ""
	if count != 0 && !current && task == "root" {
		routeNote(req, fmt.Sprintf("用户随本轮请求提交了 %d 个文件。此角色未获授权，可委派给已配置的角色或工作流。", count))
	}
	if !current && !history {
		return nil, nil
	}
	if current {
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return attachments.GrantFiles(tx, run, task)
		}); err != nil {
			return nil, errFileRead
		}
	}
	access := &attachments.FileAccess{DB: db, Run: run, TaskID: task, Current: current, History: history}
	if err := filetools.Prepare(ctx, access, req); err != nil {
		return nil, errFileRead
	}
	offered := make(map[string]bool)
	for _, tool := range req.Tools {
		if filetools.Is(tool.Name) {
			offered[tool.Name] = true
		}
	}
	return offered, nil
}
