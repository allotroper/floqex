package workflowruntime

import (
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"gorm.io/gorm"
)

func FileLoader(db *gorm.DB, run attachments.Run, task string) *attachments.FileAccess {
	return &attachments.FileAccess{DB: db, Run: run, TaskID: task, Current: true}
}

func AcceptsFiles(g *workflow.Graph) bool {
	if g == nil {
		return false
	}
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *llm.Node:
			if n.AcceptsFiles() {
				return true
			}
		case *file_read.Node:
			if n.ReadsFiles() {
				return true
			}
		}
	}
	return false
}

// The graph's typed sources are validated against the pinned nodes. Only
// server-created loaders are wired, never user-supplied inputs or templates.
type sources struct {
	starts  map[string]*start.Node
	readers map[string]*file_read.Node
	prompts map[string]workflow.PromptAttachments
}

func attachmentSources(g *workflow.Graph) (sources, error) {
	if g == nil {
		return sources{}, ErrConfiguration
	}
	prompts, err := g.AttachmentPrompts()
	if err != nil {
		return sources{}, InputError(err.Error())
	}
	s := sources{starts: make(map[string]*start.Node), readers: make(map[string]*file_read.Node), prompts: prompts}
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *start.Node:
			if n.AttachmentInput {
				s.starts[n.ID] = n
			}
		case *file_read.Node:
			s.readers[n.ID] = n
		}
	}
	return s, nil
}

// BindFiles only gives the configured nodes access to the validated turn or
// the files explicitly granted to this workflow's parent task.
func BindFiles(g *workflow.Graph, files *attachments.FileAccess) error {
	s, err := attachmentSources(g)
	if err != nil {
		return err
	}
	for _, n := range s.starts {
		n.Attachments.Files = files
	}
	found := false
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *llm.Node:
			n.Files, n.LoadFiles = nil, nil
			reader := s.prompts[n.ID].Files
			if reader == nil && !n.AcceptsFiles() {
				continue
			}
			if strings.TrimSpace(n.ProviderConfig.ProviderID) == "" || strings.TrimSpace(n.ProviderConfig.ModelID) == "" {
				return InputError(fmt.Sprintf("节点 %s（%s）接收文件前需要选择模型", n.Name, n.ID))
			}
			found = true
			if reader != nil {
				n.LoadFiles = reader.SelectedFiles
			} else if n.FileSource != nil {
				n.LoadFiles = s.readers[n.FileSource.NodeID].SelectedFiles
			} else {
				// Preserve legacy snapshots with direct file permission.
				n.Files = files
			}
		case *file_read.Node:
			n.Files = nil
			if err := n.Validate(); err != nil {
				return InputError(fmt.Sprintf("文件读取节点 %s 的操作无效", n.ID))
			}
			if !n.ReadsFiles() {
				continue
			}
			found = true
			if n.AttachmentSource != nil {
				n.Files = s.starts[n.AttachmentSource.NodeID].Attachments.Files
			} else {
				n.Files = files
			}
		}
	}
	if !found && files != nil {
		return InputError("该工作流没有配置文件输入")
	}
	return nil
}

// BindTurnAttachments validates both independent capabilities before admission.
// The file tools only receive non-image attachments. Vision keeps its existing
// provider checks and its position in the ordered attachment list.
func BindTurnAttachments(db *gorm.DB, g *workflow.Graph, run attachments.Run, in attachments.Inputs) error {
	var images *attachments.ImageAccess
	if in.HasImages() {
		images = attachments.NewImageAccess(db, run, "")
	}
	if err := BindImageAccess(db, g, run.WorkspaceID, images); err != nil {
		return err
	}
	var files *attachments.FileAccess
	if in.HasFiles() {
		files = FileLoader(db, run, "")
	}
	return BindFiles(g, files)
}
