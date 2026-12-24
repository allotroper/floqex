package workflowruntime

import (
	"context"
	"fmt"
	"strings"

	inference "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
	"gorm.io/gorm"
)

func ImageLoader(db *gorm.DB, run attachments.Run, task string) llm.ImageLoader {
	return func(ctx context.Context) ([]*inference.ImageInput, error) {
		return attachments.Images(ctx, db, run, task, true)
	}
}

func AcceptsImages(g *workflow.Graph) bool {
	if g != nil {
		for _, node := range g.Nodes {
			if n, ok := node.(*llm.Node); ok && n.AcceptsImages() {
				return true
			}
		}
	}
	return false
}

// BindImages never puts attachment data in generic inputs or outputs. An old
// Vision config without an explicit source does not grant access.
func BindImages(db *gorm.DB, g *workflow.Graph, workspace string, load llm.ImageLoader) error {
	found := false
	for _, node := range g.Nodes {
		n, ok := node.(*llm.Node)
		if !ok {
			continue
		}
		n.LoadImages = nil
		if n.Vision.Enable && n.Vision.Source != "" && !n.AcceptsImages() {
			return InputError(fmt.Sprintf("节点 %s 的图片来源无效", n.ID))
		}
		if !n.AcceptsImages() {
			continue
		}
		found = true
		yes, err := provider.SupportsVision(db, workspace, n.ProviderConfig.ProviderID, n.ProviderConfig.ModelID)
		if err != nil || !yes {
			return InputError(fmt.Sprintf("节点 %s（%s）的模型未开启图片输入", n.Name, n.ID))
		}
		n.LoadImages = load
	}
	if !found && load != nil {
		return InputError("该工作流没有配置接收本轮图片的模型节点")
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
	if !hasAttachments && !AcceptsImages(g) && !AcceptsDocuments(g) {
		return nil
	}
	filled := func(v any) bool {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s) != ""
		}
		return v != nil
	}
	values := make(map[string]any, len(inputs.Data))
	for _, v := range inputs.Data {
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
		for _, f := range n.Inputs.Data {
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
		if !hasAttachments && chatOnly && hasText && !filled(values["text"]) {
			return InputError("请输入问题或上传附件")
		}
	}
	return nil
}
