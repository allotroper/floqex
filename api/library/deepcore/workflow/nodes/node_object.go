package nodes

import (
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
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
	"sync"
)

var (
	nodeObjectBuiltInList []base.WorkflowNode
	initOnce              sync.Once
)

func GetNodeObjectBuiltInList() []base.WorkflowNode {
	initOnce.Do(func() {
		// An omitted operation in a saved graph retains the old listing behavior.
		reader := file_read.Create()
		reader.Operation = file_read.OperationExtract
		reader.TextOnlyOutput = true
		reader.IncludeImages = new(false)
		reader.Description = "提取文档正文和图片中的文字"
		reader.Inputs = nil
		reader.Outputs = reader.DeclaredOutputs()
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
			reader.Convert(),
			output_message.Create().Convert(),
		}
	})
	return nodeObjectBuiltInList
}
