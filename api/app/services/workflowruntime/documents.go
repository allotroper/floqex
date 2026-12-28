package workflowruntime

import (
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

// AcceptsDocuments retains the published capability used by older clients.
func AcceptsDocuments(g *workflow.Graph) bool {
	if g != nil {
		for _, node := range g.Nodes {
			if n, ok := node.(*llm.Node); ok && n.ReceiveDocuments && n.AcceptsFiles() {
				return true
			}
		}
	}
	return false
}
