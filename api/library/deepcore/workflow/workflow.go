package workflow

import (
	"encoding/json"
	"fmt"

	ns "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"

	"github.com/google/uuid"
)

type Graph struct {
	Nodes []base.WorkflowNode `json:"nodes"`
	Edges []Edge              `json:"edges"`
}

func (g *Graph) Clone() (*Graph, error) {
	if g == nil {
		return nil, nil
	}
	data, err := json.Marshal(g)
	if err != nil {
		return nil, err
	}
	var out Graph
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type nodeHeader struct {
	Slug string `json:"slug"`
}

func (g *Graph) UnmarshalJSON(b []byte) error {
	var tmp struct {
		Nodes []json.RawMessage `json:"nodes"`
		Edges []Edge            `json:"edges"`
	}
	if err := json.Unmarshal(b, &tmp); err != nil {
		return err
	}

	nodes := make([]base.WorkflowNode, 0, len(tmp.Nodes))
	for _, raw := range tmp.Nodes {
		var hdr nodeHeader
		if err := json.Unmarshal(raw, &hdr); err != nil {
			return fmt.Errorf("read node header: %w", err)
		}
		n, err := ns.NewNodeBySlug(hdr.Slug)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, n); err != nil {
			return fmt.Errorf("unmarshal node slug=%s: %w", hdr.Slug, err)
		}
		if entry, ok := n.(*start.Node); ok && entry.Stream && entry.Async {
			return fmt.Errorf("开始节点不能同时开启流式响应和异步调用")
		}
		nodes = append(nodes, n)
	}
	g.Nodes = nodes
	g.Edges = tmp.Edges
	return nil
}

func newStartNode() *start.Node {
	n := start.Create()
	n.ID = uuid.NewString()
	return n
}

func GetDefaultWorkflowGraph() Graph {
	return Graph{
		Nodes: []base.WorkflowNode{newStartNode().Convert()},
		Edges: []Edge{},
	}
}
