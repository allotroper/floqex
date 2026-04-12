package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/snowflake"
)

const safeIntegerMax = (1 << 53)

func inferParameterType(v any) constant.ParameterType {
	switch t := v.(type) {
	case nil:
		return constant.ParameterTypeString
	case string:
		return constant.ParameterTypeString
	case json.Number:
		return constant.ParameterTypeString
	case bool:
		return constant.ParameterTypeBool
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return constant.ParameterTypeInt
	case float32:
		if math.Trunc(float64(t)) == float64(t) {
			return constant.ParameterTypeInt
		}
		return constant.ParameterTypeFloat
	case float64:
		if math.Trunc(t) == t {
			return constant.ParameterTypeInt
		}
		return constant.ParameterTypeFloat
	case []any:
		return constant.ParameterTypeArray
	case map[string]any:
		return constant.ParameterTypeObject
	default:
		return constant.ParameterTypeString
	}
}

func normalizeValue(v any) any {
	switch t := v.(type) {
	case json.Number:
		return t
	case float64:
		if math.Trunc(t) == t && t <= safeIntegerMax && t >= -safeIntegerMax {
			return int64(t)
		}
		return t
	default:
		return v
	}
}

func toInputsFromArray(arr []any) (*base.Inputs, error) {
	out := &base.Inputs{Data: make([]base.Input, 0, len(arr))}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("invalid inputs item")
		}
		name, _ := m["name"].(string)
		if name == "" {
			return nil, errors.New("input name is required")
		}
		value := normalizeValue(m["value"])
		typeStr, _ := m["type"].(string)
		paramType := inferParameterType(value)
		if typeStr != "" {
			paramType = constant.ParameterType(typeStr)
		}
		out.Data = append(out.Data, base.Input{
			Name:  name,
			Type:  paramType,
			Value: value,
		})
	}
	return out, nil
}

func ParseRunInputs(raw json.RawMessage) (*base.Inputs, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return &base.Inputs{}, nil
	}

	var parsed any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return nil, err
	}

	switch t := parsed.(type) {
	case map[string]any:
		if data, ok := t["data"]; ok {
			arr, ok := data.([]any)
			if !ok {
				return nil, errors.New("inputs.data must be array")
			}
			return toInputsFromArray(arr)
		}
		out := &base.Inputs{Data: make([]base.Input, 0, len(t))}
		for k, v := range t {
			nv := normalizeValue(v)
			out.Data = append(out.Data, base.Input{
				Name:  k,
				Type:  inferParameterType(nv),
				Value: nv,
			})
		}
		return out, nil
	case []any:
		return toInputsFromArray(t)
	default:
		return nil, errors.New("invalid inputs format")
	}
}

func cloneInputs(in *base.Inputs) *base.Inputs {
	if in == nil {
		return &base.Inputs{}
	}
	cp := &base.Inputs{Data: make([]base.Input, len(in.Data))}
	copy(cp.Data, in.Data)
	return cp
}

func AssignStartNodeInputs(g *Graph, inputs *base.Inputs) int {
	if g == nil {
		return 0
	}
	assigned := 0
	for _, n := range g.Nodes {
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				break
			}
			rv = rv.Elem()
		}
		if !rv.IsValid() || rv.Kind() != reflect.Struct {
			continue
		}
		slugField := rv.FieldByName("Slug")
		if !slugField.IsValid() || fmt.Sprint(slugField.Interface()) != string(constant.NodeObjectSlugStart) {
			continue
		}
		inputsField := rv.FieldByName("Inputs")
		if !inputsField.IsValid() || !inputsField.CanSet() {
			continue
		}
		if inputsField.Type() == reflect.TypeOf(&base.Inputs{}) {
			inputsField.Set(reflect.ValueOf(cloneInputs(inputs)))
			assigned++
		}
	}
	return assigned
}

func UpsertInput(inputs *base.Inputs, name string, value any) *base.Inputs {
	if inputs == nil {
		inputs = &base.Inputs{}
	}
	for i := range inputs.Data {
		if inputs.Data[i].Name == name {
			inputs.Data[i].Value = value
			inputs.Data[i].Type = inferParameterType(value)
			return inputs
		}
	}
	inputs.Data = append(inputs.Data, base.Input{
		Name:  name,
		Type:  inferParameterType(value),
		Value: value,
	})
	return inputs
}

func FillEmptyStartConversationID(ins *base.Inputs) {
	if ins == nil {
		return
	}
	empty := true
	found := false
	for i := range ins.Data {
		if ins.Data[i].Name != "conversation_id" {
			continue
		}
		found = true
		switch v := ins.Data[i].Value.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				empty = false
			}
		case nil:
			// keep empty
		default:
			if strings.TrimSpace(fmt.Sprint(v)) != "" {
				empty = false
			}
		}
		break
	}
	if !found || empty {
		UpsertInput(ins, "conversation_id", snowflake.GetStringID())
	}
}

type RunContext struct {
	WorkspaceID string
	AppID       string
	UserID      string
}

func AssignGraphAppID(g *Graph, appID string) int {
	if g == nil || appID == "" {
		return 0
	}
	return assignGraphRunContext(g, RunContext{AppID: appID})
}

func AssignGraphRunContext(g *Graph, ctx RunContext) int {
	if g == nil {
		return 0
	}
	return assignGraphRunContext(g, ctx)
}

func assignGraphRunContext(g *Graph, ctx RunContext) int {
	assigned := 0
	for _, n := range g.Nodes {
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				break
			}
			rv = rv.Elem()
		}
		if !rv.IsValid() || rv.Kind() != reflect.Struct {
			continue
		}
		if ctx.WorkspaceID != "" {
			if f := rv.FieldByName("WorkspaceID"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
				f.SetString(ctx.WorkspaceID)
				assigned++
			}
		}
		if ctx.AppID != "" {
			if f := rv.FieldByName("AppID"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
				f.SetString(ctx.AppID)
				assigned++
			}
		}
		if ctx.UserID != "" {
			if f := rv.FieldByName("UserID"); f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
				f.SetString(ctx.UserID)
				assigned++
			}
		}
	}
	return assigned
}
