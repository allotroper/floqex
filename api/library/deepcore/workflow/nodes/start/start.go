package start

import (
	"context"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type Node struct {
	base.Node

	// The optional attachments variable has a separate namespace and never
	// enters Inputs/Outputs. Existing business fields keep their own values.
	AttachmentInput bool            `json:"attachment_input,omitempty"`
	Attachments     TurnAttachments `json:"-"`
	Stream          bool            `json:"stream"`
	Async           bool            `json:"async,omitempty"`
}

type TurnAttachments struct {
	Images      func(context.Context) ([]*pb.ImageInput, error)
	ImageAccess *attachments.ImageAccess
	Files       *attachments.FileAccess
}

func Create() (node *Node) {
	node = new(Node)
	node.AttachmentInput = true
	node.ID = "1"
	node.Name = "开始"
	node.Description = "工作流开始节点"
	node.IconSvg = icons.Start
	node.Slug = constant.NodeObjectSlugStart
	node.Inputs = &base.Inputs{
		Data: []base.Input{
			{Name: "text", Type: constant.ParameterTypeString, Value: nil},
			{Name: "conversation_id", Type: constant.ParameterTypeString, Value: nil},
		},
	}
	return
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	done := make(chan struct{})
	close(events) // 无流式
	close(done)

	final := func() base.FinalResult {
		// 开始节点不声明 outputs；运行期仅把 inputs 原样映射给下游（占位符 bus）
		outs := utils.OutputsFromInputs(node.Inputs)

		return base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: outs,
			Error:   "",
		}
	}

	return base.NodeRunResult{
		Events: events,
		Done:   done,
		Final:  final,
		Cancel: func() {},
	}
}
