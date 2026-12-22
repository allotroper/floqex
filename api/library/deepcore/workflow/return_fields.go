package workflow

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/code"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/start"
)

// ValidateReturnFields runs on the saved declaration before start inputs are
// replaced with per-run values. One name has one owner across the graph.
func (g Graph) ValidateReturnFields() error {
	return g.validateReturnFields(false)
}

func (g Graph) validateReturnFields(bound bool) error {
	nodes := make(map[string]base.WorkflowNode, len(g.Nodes))
	for _, n := range g.Nodes {
		id, ok := getNodeID(n)
		if ok {
			nodes[id] = n
		}
	}
	seen := map[string]bool{}
	for _, n := range g.Nodes {
		out, ok := n.(*output_message.Node)
		if !ok {
			continue
		}
		for _, f := range out.ReturnFields {
			if seen[f.Name] || f.Name == "" || f.Name != strings.TrimSpace(f.Name) || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 || strings.ContainsAny(f.Name, "{}") {
				return fmt.Errorf("输出消息 %s 的返回字段 %.80q 重复或名称无效", out.Name, f.Name)
			}
			seen[f.Name] = true
			switch f.Type {
			case constant.ParameterTypeString, constant.ParameterTypeInt, constant.ParameterTypeBool, constant.ParameterTypeFloat, constant.ParameterTypeArray, constant.ParameterTypeObject:
			default:
				return fmt.Errorf("返回字段 %s 类型无效", f.Name)
			}
			switch f.Source {
			case "constant":
				if _, valid := base.TypedParameter(f.Type, f.Value); !valid || f.NodeID != "" || f.Field != "" {
					return fmt.Errorf("返回字段 %s 需要 %s 类型的常量", f.Name, f.Type)
				}
			case "node":
				src := nodes[f.NodeID]
				if f.Value != nil || f.NodeID == "" || f.Field == "" || src == nil || f.NodeID == out.ID || (!bound && !declaresOutput(src, f.Field, f.Type)) {
					return fmt.Errorf("返回字段 %s 引用的 %s.%s 不存在或类型不匹配", f.Name, f.NodeID, f.Field)
				}
			default:
				return fmt.Errorf("返回字段 %s 来源无效", f.Name)
			}
		}
	}
	return nil
}

type outputSource interface{ DeclaredOutputs() *base.Outputs }

func declaresOutput(n base.WorkflowNode, name string, t constant.ParameterType) bool {
	if s, ok := n.(*start.Node); ok {
		if name == "text" || name == "conversation_id" {
			return t == constant.ParameterTypeString
		}
		if s.Inputs != nil && len(s.Inputs.Data) > 0 {
			for _, in := range s.Inputs.Data {
				if in.Name == name {
					return in.Type == t || in.Type == "" && t == constant.ParameterTypeString
				}
			}
			return false
		}
	}
	// Legacy start nodes declared outputs instead of inputs.
	source, ok := n.(outputSource)
	if !ok || source.DeclaredOutputs() == nil {
		return false
	}
	for _, o := range source.DeclaredOutputs().Data {
		if o.Name == name {
			return o.Type == t || o.Type == "" && t == constant.ParameterTypeString
		}
	}
	return false
}

// Resolve against actual successful results, never serialized node values,
// template strings or stream fragments. Inactive branches contribute no fields.
func (g Graph) returnValues(results map[string]base.FinalResult, skipped map[string]bool) (map[string]any, error) {
	var fields map[string]any
	for _, n := range g.Nodes {
		out, ok := n.(*output_message.Node)
		if !ok || skipped[out.ID] {
			continue
		}
		for _, f := range out.ReturnFields {
			value := f.Value
			if f.Source == "node" {
				value = nil
				if outs := results[f.NodeID].Outputs; outs != nil {
					for _, o := range outs.Data {
						if o.Name == f.Field && o.Value != nil {
							value = *o.Value
							break
						}
					}
				}
			}
			v, valid := base.TypedParameter(f.Type, value)
			if !valid {
				return nil, fmt.Errorf("返回字段 %s 缺少值或类型不是 %s", f.Name, f.Type)
			}
			if fields == nil {
				fields = map[string]any{}
			}
			fields[f.Name] = v
		}
	}
	return fields, nil
}

// An old graph can carry example output values in its schema. Never allow
// them to stand in for missing live outputs, especially a review decision.
func resetReturnSources(nodes map[string]base.WorkflowNode) {
	for _, n := range nodes {
		out, ok := n.(*output_message.Node)
		if !ok {
			continue
		}
		for _, f := range out.ReturnFields {
			if f.Source != "node" {
				continue
			}
			if c, ok := nodes[f.NodeID].(*code.Node); ok {
				if c.ReturnFields == nil {
					c.ReturnFields = map[string]bool{}
				}
				c.ReturnFields[f.Field] = true
			}
			src, ok := nodes[f.NodeID].(outputSource)
			if !ok || src.DeclaredOutputs() == nil {
				continue
			}
			for i, o := range src.DeclaredOutputs().Data {
				if o.Name == f.Field {
					src.DeclaredOutputs().Data[i].Value = nil
				}
			}
		}
	}
}
