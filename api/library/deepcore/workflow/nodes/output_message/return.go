package output_message

import "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"

// ReturnField is distinct from legacy outputs and the visible message.
// A constant is literal even if its value contains template syntax.
type ReturnField struct {
	Name   string                 `json:"name"`
	Type   constant.ParameterType `json:"type"`
	Source string                 `json:"source"`
	Value  any                    `json:"value,omitempty"`
	NodeID string                 `json:"node_id,omitempty"`
	Field  string                 `json:"field,omitempty"`
}
