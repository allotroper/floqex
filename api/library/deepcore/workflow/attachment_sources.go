package workflow

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/knowledge_base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/llm"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

type attachmentDependency struct{ from, to string }

func (g *Graph) attachmentDependencies(prompts map[string]PromptAttachments) []attachmentDependency {
	var edges []attachmentDependency
	for _, n := range g.Nodes {
		switch node := n.(type) {
		case *file_read.Node:
			if s := node.AttachmentSource; s != nil && !node.IsDisabled() {
				edges = append(edges, attachmentDependency{s.NodeID, node.ID})
			}
		case *knowledge_base.Node:
			if s := node.ImageQuerySource; s != nil {
				edges = append(edges, attachmentDependency{s.NodeID, node.ID})
			}
		case *llm.Node:
			p := prompts[node.ID]
			if p.DatasetImages != nil {
				edges = append(edges, attachmentDependency{p.DatasetImages.ID, node.ID})
			}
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

// ValidateAttachmentSourcePaths enforces explicit control flow for editable
// graphs. Published legacy snapshots still use AttachmentPrompts to bind
// their saved dependencies.
func (g *Graph) ValidateAttachmentSourcePaths() error {
	return g.validateAttachmentSourcePaths(false)
}

func (g *Graph) validateAttachmentSourcePaths(readerSourcesOnly bool) error {
	if g == nil {
		return nil
	}
	nodes := make(map[string]base.WorkflowNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if id, ok := getNodeID(node); ok {
			nodes[id] = node
		}
	}
	type requirement struct{ source, id, label string }
	var required []requirement
	for _, node := range g.Nodes {
		switch n := node.(type) {
		case *file_read.Node:
			if n.IsDisabled() || n.AttachmentSource == nil {
				continue
			}
			if _, starts := nodes[n.AttachmentSource.NodeID].(*start.Node); starts && readerSourcesOnly {
				continue
			}
			label := n.Name
			if label == "" {
				label = n.ID
			}
			required = append(required, requirement{n.AttachmentSource.NodeID, n.ID, label})
		case *knowledge_base.Node:
			if n.ImageQuerySource != nil {
				required = append(required, requirement{n.ImageQuerySource.NodeID, n.ID, n.ID})
			}
		}
	}
	if len(required) == 0 {
		return nil
	}
	edges := make(map[string][]string)
	for _, edge := range g.Edges {
		if nodes[edge.FromNodeId] != nil && nodes[edge.ToNodeId] != nil {
			edges[edge.FromNodeId] = append(edges[edge.FromNodeId], edge.ToNodeId)
		}
	}

	reachableBySource := make(map[string]map[string]bool)
	for _, node := range required {
		source := node.source
		reachable := reachableBySource[source]
		if reachable == nil {
			reachable = make(map[string]bool)
			queue := []string{source}
			for len(queue) > 0 {
				id := queue[0]
				queue = queue[1:]
				for _, next := range edges[id] {
					if !reachable[next] {
						reachable[next] = true
						queue = append(queue, next)
					}
				}
			}
			reachableBySource[source] = reachable
		}
		if source == node.id || !reachable[node.id] {
			return fmt.Errorf("节点 %.80q 的附件来源未连接，请将来源节点连接到此节点", node.label)
		}
	}
	return nil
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
	fields := make(map[base.AttachmentSource]bool)
	singleFiles := make(map[base.AttachmentSource]bool)
	starts := 0
	typed := false
	for _, n := range g.Nodes {
		id, _ := getNodeID(n)
		switch node := n.(type) {
		case *start.Node:
			starts++
			seen := make(map[string]bool)
			for _, input := range node.Declarations() {
				file := input.Type.IsFile()
				if prev, exists := seen[input.Name]; exists && (prev || file) {
					return fmt.Errorf("开始节点文件参数 %.80q 名称重复", input.Name)
				}
				seen[input.Name] = file
				if !file {
					continue
				}
				if !validReferenceName(input.Name) || input.Name == "text" || input.Name == "conversation_id" || input.Required || input.Value != nil && input.Value != "" {
					return fmt.Errorf("开始节点文件参数 %.80q 无效，请使用可选参数且不设置默认值", input.Name)
				}
				typed = true
				ref := base.AttachmentSource{NodeID: node.ID, Field: input.Name}
				fields[ref] = true
				singleFiles[ref] = input.Type == constant.ParameterTypeFile
			}
			if node.AttachmentInput && len(fields) == 0 {
				fields[base.AttachmentSource{NodeID: node.ID, Field: "attachments"}] = true
			}
			structured = structured || len(fields) > 0
		case *knowledge_base.Node:
			if err := node.ValidateImageSearch(); err != nil {
				return fmt.Errorf("知识库节点 %.80q 配置无效，%w", node.ID, err)
			}
		case *file_read.Node:
			if !node.IsDisabled() {
				structured = structured || node.ReadsImages() || node.Operation == file_read.OperationExtract ||
					node.IncludeImages != nil || node.IncludeFiles != nil
			}
		}
		nodes[id] = n
	}
	if !structured {
		return nil
	}
	if typed && starts != 1 {
		return fmt.Errorf("文件输入参数只能由一个开始节点声明")
	}
	if len(nodes) != len(g.Nodes) {
		return fmt.Errorf("工作流节点 ID 重复，无法绑定附件来源")
	}
	for _, n := range g.Nodes {
		switch node := n.(type) {
		case *file_read.Node:
			if node.IsDisabled() {
				continue
			}
			if !node.ReadsImages() && !node.ReadsFiles() {
				return fmt.Errorf("文件读取节点 %.80q 的操作无效", node.ID)
			}
			s := node.AttachmentSource
			if s != nil && fields[*s] && validReferenceName(s.NodeID) {
				continue
			}
			if !matchesReadSource(s, node.ID, "files", nodes) {
				return fmt.Errorf("文件读取节点 %.80q 需要绑定开始节点的附件输入或上游文件读取节点的 files 字段", node.ID)
			}
		case *knowledge_base.Node:
			if s := node.ImageQuerySource; s != nil &&
				(!singleFiles[*s] || !validReferenceName(s.NodeID) || s.NodeID == node.ID) {
				return fmt.Errorf("知识库节点 %.80q 需要绑定开始节点的单文件参数", node.ID)
			}
		case *llm.Node:
			if typed {
				for _, prompt := range []string{node.SystemPrompt, node.UserPrompt} {
					for _, m := range reStartPlaceholder.FindAllStringSubmatch(prompt, -1) {
						if fields[base.AttachmentSource{NodeID: m[1], Field: m[2]}] {
							return fmt.Errorf("模型节点 %.80q 需要通过文件读取节点引用文件参数 %.80q", node.ID, m[2])
						}
					}
				}
			}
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
		if err := g.validateAttachmentCycles(nodes, dependencies); err != nil {
			return err
		}
		return g.validateAttachmentSourcePaths(true)
	}
	return nil
}

func validReferenceName(name string) bool {
	return name != "" && !strings.ContainsAny(name, ".{}") &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func validAttachmentSource(s *base.AttachmentSource, consumer, field string) bool {
	return s != nil && s.Field == field && s.NodeID != consumer && validReferenceName(s.NodeID)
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
		return !from.HasTextOnlyOutput() && from.ReadsImages()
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
