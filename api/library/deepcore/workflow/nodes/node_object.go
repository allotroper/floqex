package nodes

import (
	"sync"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/conversation"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/intent_recognition"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/memory_write"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

var (
	nodeObjectBuiltInList []base.WorkflowNode
	initOnce              sync.Once
)

func GetNodeObjectBuiltInList() []base.WorkflowNode {
	initOnce.Do(func() {
		nodeObjectBuiltInList = []base.WorkflowNode{
			start.Create().Convert(),
			llm.Create().Convert(),
			code.Create().Convert(),
			conversation.Create().Convert(),
			message.Create().Convert(),
			knowledge_base.Create().Convert(),
			intent_recognition.Create().Convert(),
			memory_write.Create().Convert(),
			memory_read.Create().Convert(),
			output_message.Create().Convert(),
		}
	})
	return nodeObjectBuiltInList
}
