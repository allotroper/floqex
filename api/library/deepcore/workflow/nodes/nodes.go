package nodes

import (
	"fmt"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/conversation"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

type NodeFactory func() base.WorkflowNode

var nodeRegistry = map[string]NodeFactory{}

func init() {
	RegisterNode("file_read", func() base.WorkflowNode { return file_read.Create().Convert() })
	RegisterNode("start", func() base.WorkflowNode { return &start.Node{} })
	RegisterNode("llm", func() base.WorkflowNode {
		return &llm.Node{
			Node: base.Node{
				Slug: "llm",
				Outputs: &base.Outputs{Data: []base.Output{
					{Name: "answer", Type: constant.ParameterTypeString},
				}},
			},
		}
	})
	RegisterNode("output_message", func() base.WorkflowNode {
		return output_message.Create().Convert()
	})
	RegisterNode("code", func() base.WorkflowNode {
		return &code.Node{
			Node: base.Node{
				Slug: "code",
			},
			Language: "python",
		}
	})
	RegisterNode("conversation", func() base.WorkflowNode {
		return &conversation.Node{
			Node: base.Node{
				Slug: "conversation",
				Outputs: &base.Outputs{Data: []base.Output{
					{Name: "message_list", Type: constant.ParameterTypeArray},
				}},
			},
		}
	})
	RegisterNode("message", func() base.WorkflowNode {
		return &message.Node{
			Node: base.Node{
				Slug: "message",
				Outputs: &base.Outputs{Data: []base.Output{
					{Name: "message", Type: constant.ParameterTypeObject},
				}},
			},
		}
	})
	RegisterNode("knowledge_base", func() base.WorkflowNode {
		return knowledge_base.Create().Convert()
	})
	RegisterNode("intent_recognition", func() base.WorkflowNode {
		return intent_recognition.Create().Convert()
	})
	RegisterNode("memory_write", func() base.WorkflowNode {
		return memory_write.Create().Convert()
	})
	RegisterNode("memory_read", func() base.WorkflowNode {
		return memory_read.Create().Convert()
	})
}

func RegisterNode(slug string, fn NodeFactory) {
	if slug == "" || fn == nil {
		panic("RegisterNode: empty slug or nil factory")
	}
	if _, exists := nodeRegistry[slug]; exists {
		panic(fmt.Sprintf("RegisterNode: duplicate slug %q", slug))
	}
	nodeRegistry[slug] = fn
}

func NewNodeBySlug(slug string) (base.WorkflowNode, error) {
	fn, ok := nodeRegistry[slug]
	if !ok {
		return nil, fmt.Errorf("unknown node slug %q", slug)
	}
	return fn(), nil
}
