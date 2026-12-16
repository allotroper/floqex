package utils

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
)

func OutputsFromInputs(ins *base.Inputs) *base.Outputs {
	if ins == nil {
		return &base.Outputs{}
	}
	outs := &base.Outputs{Data: make([]base.Output, 0, len(ins.Data))}
	for _, in := range ins.Data {
		v := any(in.Value)
		outs.Data = append(outs.Data, base.Output{
			Name:     in.Name,
			Type:     in.Type,
			Value:    &v,
			Required: false,
		})
	}
	return outs
}

func MergeOutputs(left *base.Outputs, right *base.Outputs) *base.Outputs {
	if left == nil || left.Data == nil {
		cp := &base.Outputs{Data: make([]base.Output, len(right.Data))}
		copy(cp.Data, right.Data)
		return cp
	}
	if right == nil || right.Data == nil {
		return left
	}
	idx := make(map[string]int, len(left.Data))
	for i, o := range left.Data {
		idx[o.Name] = i
	}
	for _, o := range right.Data {
		if i, ok := idx[o.Name]; ok {
			left.Data[i].Type = o.Type
			left.Data[i].Value = o.Value
		} else {
			left.Data = append(left.Data, o)
		}
	}
	return left
}

func GetOutputValue(o *base.Output) (any, bool) {
	if o == nil || o.Value == nil {
		return nil, false
	}
	return *o.Value, true
}

func SetOutputValue(o *base.Output, v any) {
	if o == nil {
		return
	}
	tmp := any(v)
	o.Value = &tmp
}

func FindOutput(os *base.Outputs, name string) *base.Output {
	if os == nil || os.Data == nil {
		return nil
	}
	for i := range os.Data {
		if os.Data[i].Name == name {
			return &os.Data[i]
		}
	}
	return nil
}

func SetStringOutput(out *base.Outputs, name, val string) {
	if out == nil {
		return
	}
	v := any(val)
	if o := FindOutput(out, name); o != nil {
		o.Type = constant.ParameterTypeString
		o.Value = &v
		return
	}
	out.Data = append(out.Data, base.Output{
		Name:  name,
		Type:  constant.ParameterTypeString,
		Value: &v,
	})
}

func FailResult(ins *base.Inputs, out *base.Outputs, msg string) base.FinalResult {
	return FailField(ins, out, "", msg)
}

func FailField(ins *base.Inputs, out *base.Outputs, field, msg string) base.FinalResult {
	return base.FinalResult{
		Status:     base.RunStatusFailed,
		Inputs:     ins,
		Outputs:    out,
		Error:      msg,
		ErrorField: field,
	}
}

// 节点内部的校验错误携带字段路径。外部服务返回的错误文本不参与字段推断。
type fieldError struct {
	field, message string
}

func (e *fieldError) Error() string { return e.message }

func FieldError(field, message string) error {
	return &fieldError{field, message}
}

func FailFromError(ins *base.Inputs, out *base.Outputs, err error) base.FinalResult {
	if e, ok := errors.AsType[*fieldError](err); ok {
		return FailField(ins, out, e.field, err.Error())
	}
	return FailResult(ins, out, err.Error())
}

func ModelError(err error, field, providerID, modelID string) error {
	if strings.TrimSpace(providerID) == "" || strings.TrimSpace(modelID) == "" {
		return FieldError(field, err.Error())
	}
	return err
}

func GetInputValue(ins *base.Inputs, name string) (any, bool) {
	if ins == nil {
		return nil, false
	}
	for i := range ins.Data {
		if ins.Data[i].Name == name {
			return ins.Data[i].Value, true
		}
	}
	return nil, false
}

func GetInputString(ins *base.Inputs, name string) string {
	v, ok := GetInputValue(ins, name)
	if !ok || v == nil {
		return ""
	}
	if s, isStr := v.(string); isStr {
		return s
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func GetInputInt(ins *base.Inputs, name string, defaultValue int) int {
	v, ok := GetInputValue(ins, name)
	if !ok || v == nil {
		return defaultValue
	}
	switch t := v.(type) {
	case int:
		return t
	case int32:
		return int(t)
	case int64:
		return int(t)
	case float64:
		return int(t)
	case float32:
		return int(t)
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err == nil {
			return n
		}
	}
	return defaultValue
}

func GetInputBool(ins *base.Inputs, name string, defaultValue bool) bool {
	v, ok := GetInputValue(ins, name)
	if !ok || v == nil {
		return defaultValue
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(strings.TrimSpace(t), "true")
	}
	return defaultValue
}

func GetInputFloat(ins *base.Inputs, name string, defaultValue float32) float32 {
	v, ok := GetInputValue(ins, name)
	if !ok || v == nil {
		return defaultValue
	}
	switch t := v.(type) {
	case float32:
		return t
	case float64:
		return float32(t)
	case int:
		return float32(t)
	case int32:
		return float32(t)
	case int64:
		return float32(t)
	case json.Number:
		fv, err := t.Float64()
		if err == nil {
			return float32(fv)
		}
	case string:
		fv, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err == nil {
			return float32(fv)
		}
	}
	return defaultValue
}
