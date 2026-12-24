package workflowruntime

import (
	"context"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"gorm.io/gorm"
)

func DocumentLoader(db *gorm.DB, run attachments.Run, task string) llm.DocumentLoader {
	return func(ctx context.Context) (string, error) {
		return attachments.Documents(ctx, db, run, task)
	}
}

func AcceptsDocuments(g *workflow.Graph) bool {
	if g != nil {
		for _, node := range g.Nodes {
			if n, ok := node.(*llm.Node); ok && n.ReceiveDocuments {
				return true
			}
		}
	}
	return false
}

// Documents use ordinary user text. Neither image capability nor a similarly
// named start parameter grants a node permission to read them.
func BindDocuments(g *workflow.Graph, load llm.DocumentLoader) error {
	found := false
	for _, node := range g.Nodes {
		n, ok := node.(*llm.Node)
		if !ok {
			continue
		}
		n.LoadDocuments = nil
		if !n.ReceiveDocuments {
			continue
		}
		if strings.TrimSpace(n.ProviderConfig.ProviderID) == "" || strings.TrimSpace(n.ProviderConfig.ModelID) == "" {
			return InputError(fmt.Sprintf("节点 %s（%s）接收文档前需要选择模型", n.Name, n.ID))
		}
		found = true
		n.LoadDocuments = load
	}
	if !found && load != nil {
		return InputError("该工作流没有配置接收本轮文档的模型节点")
	}
	return nil
}
