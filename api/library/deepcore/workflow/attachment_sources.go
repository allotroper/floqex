package workflow

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

type attachmentDependency struct{ from, to string }

func (g *Graph) attachmentDependencies(prompts map[string]PromptAttachments) []attachmentDependency {
	var edges []attachmentDependency
	for _, n := range g.Nodes {
		switch node := n.(type) {
		case *file_read.Node:
			if s := node.AttachmentSource; s != nil {
				edges = append(edges, attachmentDependency{s.NodeID, node.ID})
			}
		case *llm.Node:
			p := prompts[node.ID]
			for id := range p.texts {
				edges = append(edges, attachmentDependency{id, node.ID})
			}
			for _, reader := range []*file_read.Node{p.Images, p.Files} {
				if reader != nil {
					edges = append(edges, attachmentDependency{reader.ID, node.ID})
				}
			}
			for _, s := range []*base.AttachmentSource{node.ImageSource, node.FileSource} {
				if s != nil {
					edges = append(edges, attachmentDependency{s.NodeID, node.ID})
				}
			}
		}
	}
	return edges
}

// ValidateAttachmentSources checks structured references without loading
// private objects. Unmarked legacy graphs retain their existing inputs.
func (g *Graph) ValidateAttachmentSources() error {
	_, err := g.AttachmentPrompts()
	return err
}

// AttachmentPrompts returns only validated bindings for this graph.
func (g *Graph) AttachmentPrompts() (map[string]PromptAttachments, error) {
	if g == nil {
		return nil, nil
	}
	prompts, err := g.compileAttachmentPrompts()
	if err != nil {
		return nil, err
	}
	if err := g.validateAttachmentSources(prompts); err != nil {
		return nil, err
	}
	return prompts, nil
}

func (g *Graph) validateAttachmentSources(prompts map[string]PromptAttachments) error {
	dependencies := g.attachmentDependencies(prompts)
	structured := len(dependencies) > 0
	nodes := make(map[string]base.WorkflowNode, len(g.Nodes))
	for _, n := range g.Nodes {
		id, _ := getNodeID(n)
		switch node := n.(type) {
		case *start.Node:
			structured = structured || node.AttachmentInput
		case *file_read.Node:
			structured = structured || node.ReadsImages() || node.Operation == file_read.OperationExtract ||
				node.IncludeImages != nil || node.IncludeFiles != nil
		}
		nodes[id] = n
	}
	if !structured {
		return nil
	}
	if len(nodes) != len(g.Nodes) {
		return fmt.Errorf("工作流节点 ID 重复，无法绑定附件来源")
	}
	for _, n := range g.Nodes {
		switch node := n.(type) {
		case *file_read.Node:
			if !node.ReadsImages() && !node.ReadsFiles() {
				return fmt.Errorf("文件读取节点 %.80q 的操作无效", node.ID)
			}
			s := node.AttachmentSource
			var from *start.Node
			if s != nil {
				from, _ = nodes[s.NodeID].(*start.Node)
			}
			if !validAttachmentSource(s, node.ID, "attachments") || from == nil || !from.AttachmentInput {
				return fmt.Errorf("文件读取节点 %.80q 需要绑定开始节点的附件输入", node.ID)
			}
		case *llm.Node:
			receivesFiles := node.ReceiveDocuments
			if node.ReceiveFiles != nil {
				receivesFiles = *node.ReceiveFiles
			}
			if receivesFiles || node.Vision.Enable && node.Vision.Source == "turn.attachments" {
				return fmt.Errorf("模型节点 %.80q 需要通过文件读取节点接收附件", node.ID)
			}
			if node.ImageSource != nil && !matchesReadSource(node.ImageSource, node.ID, "images", nodes) {
				return fmt.Errorf("模型节点 %.80q 需要绑定文件读取节点的图片输出", node.ID)
			}
			if node.FileSource != nil && !matchesReadSource(node.FileSource, node.ID, "files", nodes) {
				return fmt.Errorf("模型节点 %.80q 需要绑定文件读取节点的文件输出", node.ID)
			}
		}
	}
	if len(dependencies) > 0 {
		return g.validateAttachmentCycles(nodes, dependencies)
	}
	return nil
}

func validAttachmentSource(s *base.AttachmentSource, consumer, field string) bool {
	return s != nil && s.Field == field && s.NodeID != "" && s.NodeID != consumer &&
		!strings.ContainsAny(s.NodeID, ".{}") && strings.IndexFunc(s.NodeID, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) < 0
}

func matchesReadSource(s *base.AttachmentSource, consumer, field string, nodes map[string]base.WorkflowNode) bool {
	if !validAttachmentSource(s, consumer, field) {
		return false
	}
	from, ok := nodes[s.NodeID].(*file_read.Node)
	if !ok {
		return false
	}
	switch field {
	case "images":
		return from.ReadsImages()
	case "files":
		return from.ProvidesFileReferences()
	default:
		return false
	}
}

func (g *Graph) validateAttachmentCycles(nodes map[string]base.WorkflowNode, dependencies []attachmentDependency) error {
	edges, degree := make(map[string][]string, len(nodes)), make(map[string]int, len(nodes))
	templates := templateResolver{pattern: reStartPlaceholder, starts: make(map[string]map[string]constant.ParameterType)}
	for id, node := range nodes {
		degree[id] = 0
		if _, ok := node.(*start.Node); ok {
			templates.starts[id] = map[string]constant.ParameterType{}
		}
	}
	add := func(from, to string) {
		if nodes[from] == nil || nodes[to] == nil || slices.Contains(edges[from], to) {
			return
		}
		edges[from] = append(edges[from], to)
		degree[to]++
	}
	for _, edge := range g.Edges {
		add(edge.FromNodeId, edge.ToNodeId)
	}
	for _, edge := range dependencies {
		add(edge.from, edge.to)
	}
	for id, node := range nodes {
		if _, ok := node.(*start.Node); ok {
			continue
		}
		for _, from := range collectPlaceholderRefs(node, templates, PromptAttachments{}) {
			if from != id {
				add(from, id)
			}
		}
	}
	if hasCycle(degree, edges) {
		return fmt.Errorf("工作流的附件来源形成循环依赖")
	}
	return nil
}
