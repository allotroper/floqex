package output_message

import (
	"context"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type Node struct {
	base.Node
	ReturnFields []ReturnField `json:"return_fields,omitempty"`
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "output_message"
	node.Name = "输出消息"
	node.Description = "输出工作流结果"
	node.Slug = constant.NodeObjectSlugOutputMessage
	node.IconSvg = icons.OutputMessage
	node.Inputs = &base.Inputs{
		Data: []base.Input{
			{Name: "output", Type: constant.ParameterTypeString, Value: ""},
		},
	}
	node.Outputs = &base.Outputs{Data: []base.Output{}}
	return
}

func (n *Node) Convert() base.WorkflowNode {
	n.Node.Convert()
	return n
}

func (n *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event)
	done := make(chan struct{})
	close(events)
	close(done)

	final := func() base.FinalResult {
		gen := utils.OutputsFromInputs(n.Inputs)
		outs := utils.MergeOutputs(n.Outputs, gen)

		return base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  n.Inputs,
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
