package memory_read

import (
	"context"
	"strings"

	"github.com/allotroper/floqex/api/app/services/memory"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	deepmemory "github.com/allotroper/floqex/api/library/deepcore/memory"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type Node struct {
	base.Node

	MemoryScope string `json:"-"`

	UserScoped      bool                       `json:"user_scoped,omitempty"`
	RetrievalMethod *knowledge.RetrievalMethod `json:"retrieval_method,omitempty"`
}

func Create() *Node {
	node := new(Node)
	node.ID = "memory_read"
	node.Name = "记忆读取"
	node.Description = "从记忆分段中检索正文"
	node.IconSvg = icons.MemoryRead
	node.Slug = constant.NodeObjectSlugMemoryRead
	node.Inputs = defaultInputs()
	node.Outputs = &base.Outputs{Data: []base.Output{
		{Name: "memory_results", Type: constant.ParameterTypeArray},
	}}
	return node
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func cloneRetrievalMethod(src *knowledge.RetrievalMethod) knowledge.RetrievalMethod {
	if src == nil {
		return knowledge.RetrievalMethod{}
	}
	rm := *src
	if src.ScoreThreshold != nil {
		v := *src.ScoreThreshold
		rm.ScoreThreshold = &v
	}
	if src.Weights != nil {
		w := *src.Weights
		if src.Weights.Vector != nil {
			vv := *src.Weights.Vector
			w.Vector = &vv
		}
		if src.Weights.Keyword != nil {
			kw := *src.Weights.Keyword
			w.Keyword = &kw
		}
		rm.Weights = &w
	}
	return rm
}

func (node *Node) buildRetrievalMethod() knowledge.RetrievalMethod {
	rm := cloneRetrievalMethod(node.RetrievalMethod)
	if rm.TopK <= 0 {
		rm.TopK = 10
	}
	return rm
}

func defaultInputs() *base.Inputs {
	return &base.Inputs{Data: []base.Input{
		{Name: "source_id", Type: constant.ParameterTypeString, Value: ""},
		{Name: "content", Type: constant.ParameterTypeString, Value: ""},
	}}
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	go func() {
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{Data: []base.Output{}}
		}

		workspaceID := strings.TrimSpace(node.WorkspaceID)
		appID := strings.TrimSpace(node.AppID)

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

		sourceID := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "source_id"))
		if sourceID == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "inputs.source_id", "source_id is required")
			return
		}

		retrievalMethod := node.buildRetrievalMethod()
		if strings.TrimSpace(retrievalMethod.SearchMethod) == "" {
			finalCh <- nodeutils.FailField(node.Inputs, out, "retrieval_method", "retrieval_method.search_method is required")
			return
		}

		scope, err := deepmemory.ConversationScope(node.UserScoped, node.UserID)
		if node.MemoryScope != "" {
			scope = node.MemoryScope
		}
		if err != nil {
			finalCh <- nodeutils.FailResult(node.Inputs, out, err.Error())
			return
		}
		docs, err := memory.SearchContent(
			ctx,
			workspaceID,
			appID,
			scope,
			deepmemory.SourceTypeConversation,
			sourceID,
			content,
			retrievalMethod,
			"",
		)
		if err != nil {
			finalCh <- nodeutils.FailResult(node.Inputs, out, err.Error())
			return
		}

		hits := make([]string, 0, len(docs))
		for _, doc := range docs {
			content := strings.TrimSpace(doc.PageContent)
			if content != "" {
				hits = append(hits, content)
			}
		}

		var outVal any = hits
		if o := nodeutils.FindOutput(out, "memory_results"); o != nil {
			o.Type = constant.ParameterTypeArray
			nodeutils.SetOutputValue(o, outVal)
		} else {
			out.Data = append(out.Data, base.Output{
				Name:  "memory_results",
				Type:  constant.ParameterTypeArray,
				Value: &outVal,
			})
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
