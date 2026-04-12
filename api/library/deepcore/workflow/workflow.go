package workflow

import (
	"encoding/json"
	"fmt"
	"sync"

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
		nodes = append(nodes, n)
	}
	g.Nodes = nodes
	g.Edges = tmp.Edges
	return nil
}

var (
	defaultWorkflowNodes []base.WorkflowNode
	initOnce             sync.Once
)

func GetDefaultWorkflowGraph() Graph {
	initOnce.Do(func() {
		startNode := start.Create()
		startNode.ID = uuid.NewString()
		startNode.Position = base.Position{
			X: 0,
			Y: 0,
		}

		defaultWorkflowNodes = []base.WorkflowNode{
			startNode.Convert(),
		}
	})

	return Graph{
		Nodes: defaultWorkflowNodes,
		Edges: []Edge{},
	}
}
