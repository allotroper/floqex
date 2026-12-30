package workflowruntime

import (
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"gorm.io/gorm"
)

func ImageLoader(db *gorm.DB, run attachments.Run, task string) llm.ImageLoader {
	return attachments.NewImageAccess(db, run, task).LoadAll
}

func AcceptsImages(g *workflow.Graph) bool {
	if g != nil {
		readerIDs := make(map[string]bool)
		for _, node := range g.Nodes {
			if reader, ok := node.(*file_read.Node); ok {
				readerIDs[reader.ID] = true
			}
		}
		for _, node := range g.Nodes {
			if n, ok := node.(*file_read.Node); ok && n.ReadsImages() &&
				(n.AttachmentSource == nil || !readerIDs[n.AttachmentSource.NodeID]) {
				return true
			}
			if n, ok := node.(*knowledge_base.Node); ok && n.SearchesImages() && n.ImageQuerySource != nil {
				return true
			}
			if n, ok := node.(*llm.Node); ok && n.AcceptsImages() && !n.PromptImages {
				return true
			}
		}
	}
	return false
}

// BindImages never puts attachment data in generic inputs or outputs. An old
// Vision config without an explicit source does not grant access.
func BindImages(db *gorm.DB, g *workflow.Graph, workspace string, load llm.ImageLoader) error {
	return bindImages(db, g, workspace, nil, load)
}

// BindImageAccess lets typed image readers select metadata without opening any
// objects. Legacy vision nodes can still request their complete turn.
func BindImageAccess(db *gorm.DB, g *workflow.Graph, workspace string, images *attachments.ImageAccess) error {
	return bindImages(db, g, workspace, images, nil)
}

func bindImages(db *gorm.DB, g *workflow.Graph, workspace string, images *attachments.ImageAccess, load llm.ImageLoader) error {
	s, err := attachmentSources(g)
	if err != nil {
		return err
	}
	return s.bindImages(db, g, workspace, images, load)
}

func (s sources) bindImages(db *gorm.DB, g *workflow.Graph, workspace string, images *attachments.ImageAccess, load llm.ImageLoader) error {
	found := false
	for _, node := range g.Nodes {
		if search, ok := node.(*knowledge_base.Node); ok {
			search.ImageAccess, search.LoadQueryImages = nil, nil
			if !search.SearchesImages() {
				continue
			}
			var ds core_dataset.CoreDataset
			if workspace == "" || db == nil || db.Where("id = ? AND workspace_id = ?", search.DatabaseID, workspace).First(&ds).Error != nil || ds.DatasetType != "image" {
				return InputError(fmt.Sprintf("知识库节点 %s（%s）引用的图片知识库不存在", search.Name, search.ID))
			}
			if source := search.ImageQuerySource; source != nil {
				found = true
				if s.fields != nil {
					search.ImageAccess = s.fields[source.Field].images
				} else {
					search.ImageAccess, search.LoadQueryImages = images, load
				}
			}
			continue
		}
		if reader, ok := node.(*file_read.Node); ok {
			reader.Images, reader.LoadImages = nil, nil
			if reader.AttachmentSource != nil && s.readers[reader.AttachmentSource.NodeID] != nil {
				// An upstream files field supplies a scoped FileAccess only.
				continue
			}
			if reader.ReadsImages() {
				if reader.AttachmentSource == nil {
					return InputError("请为文件读取节点选择开始节点的文件参数")
				}
				reader.Images, reader.LoadImages = images, load
				if s.fields != nil {
					reader.Images = s.fields[reader.AttachmentSource.Field].images
				}
				found = true
			}
			continue
		}
		n, ok := node.(*llm.Node)
		if !ok {
			continue
		}
		n.LoadImages = nil
		prompt := s.prompts[n.ID]
		n.PromptImages = prompt.Images != nil || prompt.DatasetImages != nil
		if n.Vision.Enable && n.Vision.Source != "" && !n.AcceptsImages() {
			return InputError(fmt.Sprintf("节点 %s 的图片来源无效", n.ID))
		}
		if !n.AcceptsImages() {
			continue
		}
		found = found || prompt.DatasetImages == nil
		yes, err := provider.SupportsVision(db, workspace, n.ProviderConfig.ProviderID, n.ProviderConfig.ModelID)
		if err != nil || !yes {
			return InputError(fmt.Sprintf("节点 %s（%s）的模型未开启图片输入", n.Name, n.ID))
		}
		if prompt.DatasetImages != nil {
			n.LoadImages = prompt.DatasetImages.SelectedImages
		} else if reader := prompt.Images; reader != nil {
			n.LoadImages = reader.SelectedImages
		} else if n.ImageSource != nil {
			n.LoadImages = s.readers[n.ImageSource.NodeID].SelectedImages
		} else if images != nil {
			n.LoadImages = images.LoadAll
		} else {
			n.LoadImages = load
		}
	}
	if !found && (images != nil || load != nil) {
		return InputError("该工作流没有配置读取输入图片的节点")
	}
	return nil
}

func CheckVision(db *gorm.DB, workspace, app, version string) error {
	s, err := load(db, workspace, app, version)
	if err != nil {
		return err
	}
	if !s.spec.AcceptsImages {
		return ErrConfiguration
	}
	return BindImages(db, s.graph, workspace, nil)
}

// CheckTurnInputs preserves the legacy debug input forms (plain map and typed
// data). Attachments can replace the chat text but never a required business field.
func CheckTurnInputs(g *workflow.Graph, inputs *base.Inputs, hasAttachments bool) error {
	filled := func(v any) bool {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s) != ""
		}
		return v != nil
	}
	values := make(map[string]any, len(inputs.Data))
	for _, v := range inputs.Data {
		if v.Type.IsFile() {
			return InputError("请通过 attachments 提交文件参数")
		}
		values[v.Name] = v.Value
	}
	if hasAttachments {
		if _, ok := values["text"]; !ok {
			workflow.UpsertInput(inputs, "text", "")
		}
	}
	for _, node := range g.Nodes {
		n, ok := node.(*start.Node)
		if !ok || n.Inputs == nil {
			continue
		}
		chatOnly, hasText := true, false
		for _, f := range n.Declarations() {
			if f.Type.IsFile() {
				if _, ok := values[f.Name]; ok {
					return InputError(fmt.Sprintf("请通过 attachments 提交文件参数 %.80q", f.Name))
				}
				continue
			}
			switch f.Name {
			case "text":
				hasText = true
			case "conversation_id", "":
				continue
			default:
				chatOnly = false
				if !hasAttachments {
					continue
				}
				v, present := values[f.Name]
				if !present && filled(f.Value) {
					inputs.Data = append(inputs.Data, f)
					continue
				}
				if f.Required && !filled(v) {
					return InputError(fmt.Sprintf("缺少必填参数 inputs.%s", f.Name))
				}
			}
		}
		if !hasAttachments && chatOnly && hasText && !filled(values["text"]) && (AcceptsImages(g) || AcceptsFiles(g)) {
			return InputError("请输入问题或上传附件")
		}
	}
	return nil
}
