// Package external runs published workflows without impersonating a Plaza user.
package external

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/conversation"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrConfiguration = errors.New("external: unsupported or invalid release")
	ErrWorkflow      = errors.New("external: workflow failed")
)

type Answer struct {
	RunID          string `json:"run_id"`
	Status         string `json:"status"`
	ConversationID string `json:"conversation_id"`
	Answer         string `json:"answer"`
}

func ValidConversation(id string) bool {
	if id == "" {
		return true
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func RunWorkflow(ctx context.Context, db *gorm.DB, p apikey.Principal, appID, query, conversationID string) (Answer, error) {
	if p.KeyID == "" || p.AppMode != core_app.AppModeWorkflow || !slices.Contains(p.AppIDs, appID) {
		return Answer{}, apikey.ErrDenied
	}
	var release core_app_release.CoreAppRelease
	err := db.WithContext(ctx).Where("workspace_id=? AND app_id=? AND enabled=? AND mode IN ?", p.WorkspaceID, appID, true, []string{core_app.AppModeWorkflow, ""}).Take(&release).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Answer{}, apikey.ErrDenied
	}
	if err != nil {
		return Answer{}, err
	}
	graph, err := plaza.LoadWorkflowGraphFromRelease(release)
	if err != nil {
		return Answer{}, ErrConfiguration
	}
	if conversationID == "" {
		conversationID = snowflake.GetStringID()
	}
	inputs := workflow.UpsertInput(nil, "text", query)
	workflow.UpsertInput(inputs, "conversation_id", conversationID)
	starts, _ := plaza.BindWorkflowGraphInputs(graph, inputs, workflow.RunContext{
		WorkspaceID: p.WorkspaceID, AppID: appID, UserID: p.KeyID,
	})
	if starts != 1 || !prepareNodes(graph, p, conversationID) {
		return Answer{}, ErrConfiguration
	}
	if err := graph.PrepareSkills(db, p.WorkspaceID, p.UserID); err != nil {
		return Answer{}, ErrConfiguration
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	runID := uuid.NewString()
	r := workflow.RunGraph(ctx, *graph, workflow.RunOption{
		Workers: 1, PerNodeTimeout: 30 * time.Second, CancelOnFirstError: true,
		LiteralStartInputs: true, RunID: runID, WorkflowID: appID,
	}, nil)
	if ctx.Err() != nil {
		return Answer{}, ctx.Err()
	}
	answer := workflow.AssistantOutputText(*graph, r)
	if r.Err != nil || answer == "" {
		return Answer{}, ErrWorkflow
	}
	return Answer{RunID: runID, Status: "succeeded", ConversationID: conversationID, Answer: answer}, nil
}

// Never let a template select a private conversation, a different memory
// source or an arbitrary knowledge base. Only this freshly decoded copy changes.
func prepareNodes(g *workflow.Graph, p apikey.Principal, conversationID string) bool {
	output := false
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *conversation.Node, *message.Node:
			// Legacy chat nodes look up global conversation IDs without a key scope.
			return false
		case *code.Node:
			// Older nodes could take executable source from a dynamic input.
			if strings.TrimSpace(n.Code) == "" {
				return false
			}
		case *knowledge_base.Node:
			if strings.TrimSpace(n.DatabaseID) == "" {
				return false
			}
		case *memory_read.Node:
			n.UserScoped = true
			n.Inputs = workflow.UpsertInput(n.Inputs, "source_id", conversationID)
		case *memory_write.Node:
			n.UserScoped = true
			n.Inputs = workflow.UpsertInput(n.Inputs, "source_id", conversationID)
		case *llm.Node:
			// Skill resolution checks live membership and excludes personal skills.
			if len(n.SkillBindings) > 0 {
				n.UserID = p.UserID
			}
		case *output_message.Node:
			output = true
		}
	}
	return output
}
