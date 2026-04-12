package workflow

import (
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
)

func GetNodeObjects() (nodeObjects []base.WorkflowNode) {
	return nodes.GetNodeObjectBuiltInList()
}
