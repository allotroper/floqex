package base

import (
	"context"
	"net/url"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
)

type WorkflowNode interface {
	GetIconUrl() string
	SetIconUrl(iconUrl string)
	Convert() WorkflowNode
	Run(ctx context.Context) NodeRunResult
}

type NodeFactory func() WorkflowNode

// AttachmentSource is a typed graph reference. It is never populated from
// user parameters or evaluated as a string template.
type AttachmentSource struct {
	NodeID string `json:"node_id"`
	Field  string `json:"field"`
}

var NodeRegistry = map[string]NodeFactory{}

func RegisterNode(slug string, fn NodeFactory) {
	NodeRegistry[slug] = fn
}

type Node struct {
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Slug        constant.NodeObjectSlug `json:"slug"`
	IconUrl     string                  `json:"icon_url,omitempty"`
	IconSvg     string                  `json:"icon_svg,omitempty"`
	Inputs      *Inputs                 `json:"inputs,omitempty"`
	Outputs     *Outputs                `json:"outputs,omitempty"`
	Position    Position                `json:"position,omitempty"`
	Parent      *WorkflowNode           `json:"parent,omitempty"`

	// 运行上下文（与 inputs 同级，运行前由 AssignGraphRunContext 注入，不占用用户自定义参数）
	WorkspaceID string `json:"workspace_id,omitempty"`
	AppID       string `json:"app_id,omitempty"`
	UserID      string `json:"user_id,omitempty"`
}

type Inputs struct {
	Data []Input `json:"data,omitempty"`
}

type Outputs struct {
	Data []Output `json:"data,omitempty"`
}

type Input struct {
	Name     string                 `json:"name"`
	Type     constant.ParameterType `json:"type"`
	Value    interface{}            `json:"value"`
	Required bool                   `json:"required,omitempty"`
}

type Output struct {
	Name string                 `json:"name"`
	Type constant.ParameterType `json:"type"`

	Value *interface{} `json:"value,omitempty"`

	// Only Slug: 1. start 2. input
	Required bool `json:"required,omitempty"`
}

type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (node *Node) GetIconUrl() string {
	return node.IconUrl
}

func (node *Node) SetIconUrl(iconUrl string) {
	node.IconUrl = iconUrl
}

func (node *Node) Convert() WorkflowNode {
	raw := node.GetIconUrl()
	if raw != "" && !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		joined, err := url.JoinPath(constant.GetApp().MainUrl, raw)
		if err != nil {
			panic(err)
		}
		node.SetIconUrl(joined)
	}
	return node
}

func (node *Node) Run(ctx context.Context) NodeRunResult {
	return NodeRunResult{}
}

func (node *Node) DeclaredOutputs() *Outputs { return node.Outputs }
