package memory_write

import (
	"context"
	"strings"

	"github.com/allotroper/floqex/api/app/services/memory"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type Node struct {
	base.Node

	MemoryScope string `json:"-"`

	UserScoped         bool               `json:"user_scoped,omitempty"`
	SummaryModel       SummaryModelConfig `json:"summary_model"`
	SummaryModelParams SummaryModelParams `json:"summary_model_params"`
	EnableShortTerm    bool               `json:"enable_short_term"`
	EnableLongTerm     bool               `json:"enable_long_term"`
}

type SummaryModelConfig struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name,omitempty"`
	ModelID      string `json:"model_id"`
	ModelName    string `json:"model_name,omitempty"`
}

type SummaryModelParams = modelbase.ChatParams

func Create() *Node {
	node := new(Node)
	node.ID = "memory_write"
	node.Name = "记忆添加"
	node.Description = "写入记忆分段"
	node.IconSvg = icons.MemoryWrite
	node.Slug = constant.NodeObjectSlugMemoryWrite
	node.Inputs = &base.Inputs{Data: []base.Input{
		{Name: "source_id", Type: constant.ParameterTypeString, Value: ""},
		{Name: "content", Type: constant.ParameterTypeString},
	}}
	node.Outputs = &base.Outputs{Data: []base.Output{
		{Name: "library_id", Type: constant.ParameterTypeString},
		{Name: "segment_id", Type: constant.ParameterTypeString},
		{Name: "long_term_segment_id", Type: constant.ParameterTypeString},
	}}
	node.EnableShortTerm = true
	node.EnableLongTerm = false
	return node
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	go func() {
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}

		workspaceID := strings.TrimSpace(node.WorkspaceID)
		appID := strings.TrimSpace(node.AppID)
		userID := strings.TrimSpace(node.UserID)

		if workspaceID == "" {
			finalCh <- nodeutils.FailResult(node.Inputs, out, "workspace_id is required")
			return
		}
		if appID == "" {
			finalCh <- nodeutils.FailResult(node.Inputs, out, "app_id is required (inject from run context or input)")
			return
		}

		content := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "content"))
		if content == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "inputs.content", "content is required")
			return
		}
		if !node.EnableShortTerm && !node.EnableLongTerm {
			finalCh <- nodeutils.FailField(node.Inputs, out, "memory_layers", "at least one of enable_short_term/enable_long_term must be true")
			return
		}
		if node.EnableLongTerm && userID == "" {
			finalCh <- nodeutils.FailResult(node.Inputs, out, "user_id is required when enable_long_term is true")
			return
		}

		sourceID := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "source_id"))
		if sourceID == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "inputs.source_id", "source_id is required")
			return
		}

		summaryModel := memory.SummaryModelConfig{
			ProviderID: node.SummaryModel.ProviderID,
			ModelID:    node.SummaryModel.ModelID,
			Params:     node.SummaryModelParams,
		}
		if node.EnableShortTerm {
			scope, err := deepmemory.ConversationScope(node.UserScoped, userID)
			if node.MemoryScope != "" {
				scope = node.MemoryScope
			}
			if err != nil {
				finalCh <- nodeutils.FailResult(node.Inputs, out, err.Error())
				return
			}
			result, err := memory.WriteShortTermMemory(
				ctx,
				workspaceID, appID, sourceID, content,
				memory.ShortTermWriteOption{
					Scope:                  scope,
					CompressRoundThreshold: 20,
					CompressTokenThreshold: 3000,
					CompressHourThreshold:  24,
					SummaryModel:           summaryModel,
				},
			)
			if err != nil {
				err = nodeutils.ModelError(err, "summary_model", summaryModel.ProviderID, summaryModel.ModelID)
				finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
				return
			}
			nodeutils.SetStringOutput(out, "library_id", result.LibraryID)
			nodeutils.SetStringOutput(out, "segment_id", result.InsertedSegment)
			if result.Compressed {
				nodeutils.SetStringOutput(out, "summary_segment_id", result.SummarySegmentID)
			}
		}
		if node.EnableLongTerm {
			lt, err := memory.WriteLongTermMemory(
				ctx,
				workspaceID, appID, userID, content,
				memory.LongTermWriteOption{
					Scope:        node.MemoryScope,
					SummaryModel: summaryModel,
				},
			)
			if err != nil {
				err = nodeutils.ModelError(err, "summary_model", summaryModel.ProviderID, summaryModel.ModelID)
				finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
				return
			}
			if lt.Wrote {
				nodeutils.SetStringOutput(out, "long_term_segment_id", lt.SegmentID)
			}
		}
		finalCh <- base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: out,
		}
	}()

	return base.NodeRunResult{
		Events: events,
		Final:  func() base.FinalResult { return <-finalCh },
		Cancel: func() {},
	}
}
