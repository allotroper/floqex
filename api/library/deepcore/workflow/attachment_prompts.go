package workflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
)

// PromptAttachments is compiled from the author's original user prompt.
// Never discover permissions by searching interpolated user or file data.
type PromptAttachments struct {
	Images, Files *file_read.Node
	texts         map[string]*file_read.Node
}

func (g *Graph) compileAttachmentPrompts() (map[string]PromptAttachments, error) {
	readers := make(map[string]*file_read.Node)
	for _, n := range g.Nodes {
		if reader, ok := n.(*file_read.Node); ok && (reader.AttachmentSource != nil || reader.IsDisabled()) {
			readers[reader.ID] = reader
		}
	}
	plans := make(map[string]PromptAttachments)
	if len(readers) == 0 {
		return plans, nil
	}
	for _, n := range g.Nodes {
		model, ok := n.(*llm.Node)
		if !ok {
			continue
		}
		var plan PromptAttachments
		for _, match := range reStartPlaceholder.FindAllStringSubmatch(model.UserPrompt, -1) {
			reader := readers[match[1]]
			if reader == nil {
				continue
			}
			field := match[2]
			if field != "images" && field != "files" && field != "text" {
				continue
			}
			ref := &base.AttachmentSource{NodeID: reader.ID, Field: field}
			if !validAttachmentSource(ref, model.ID, field) ||
				(field == "images" && (reader.HasTextOnlyOutput() || !reader.ReadsImages())) ||
				(field == "files" && !reader.ProvidesFileReferences()) ||
				(field == "text" && !reader.ReadsFiles() && !reader.HasTextOnlyOutput() && !reader.IsDisabled()) {
				return nil, fmt.Errorf("模型节点 %.80q 的用户提示词引用了无效的文件读取输出 %.100q", model.ID, match[0])
			}
			if field == "text" {
				if plan.texts == nil {
					plan.texts = make(map[string]*file_read.Node)
				}
				plan.texts[reader.ID] = reader
				continue
			}
			slot, old := &plan.Files, model.FileSource
			if field == "images" {
				slot, old = &plan.Images, model.ImageSource
			}
			if (*slot != nil && *slot != reader) || (old != nil && old.NodeID != reader.ID) {
				return nil, fmt.Errorf("模型节点 %.80q 的 %s 只能引用一个文件读取节点", model.ID, field)
			}
			*slot = reader
		}
		if plan.Images != nil || plan.Files != nil || len(plan.texts) > 0 {
			plans[model.ID] = plan
		}
	}
	return plans, nil
}

func (p PromptAttachments) references(id, field string) bool {
	switch field {
	case "images":
		return p.Images != nil && p.Images.ID == id
	case "files":
		return p.Files != nil && p.Files.ID == id
	case "text":
		return p.texts[id] != nil
	}
	return false
}

// Expand only the requested text, outside the scheduler lock. Images and
// file manifests travel through their typed inference inputs exactly once.
func (p PromptAttachments) values(ctx context.Context) (map[string]string, error) {
	values := make(map[string]string)
	if p.Images != nil {
		values[p.Images.ID+".images"] = ""
	}
	if p.Files != nil {
		values[p.Files.ID+".files"] = ""
	}
	for id, reader := range p.texts {
		text, err := reader.SelectedText(ctx)
		if err != nil {
			return nil, fmt.Errorf("文件读取节点 %.80q 提取正文失败，%w", id, err)
		}
		values[id+".text"] = strings.Join(text, "\n\n")
	}
	return values, nil
}
