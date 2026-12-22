package code

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

const (
	defaultTimeoutSeconds = 30
	maxTimeoutSeconds     = 300
)

type Node struct {
	base.Node

	Language       string `json:"language"`
	Code           string `json:"code"`
	TimeoutSeconds int    `json:"timeout_seconds"`

	// Explicit returns must come from the top level, not a legacy flattened alias.
	ReturnFields map[string]bool `json:"-"`
}

const defaultPythonCode = `def main(args: Args) -> Output:
    params = args.get("params", {})
    # 在此编写你的代码逻辑
    result = {
        "output": params,
    }
    return result
`

func Create() (node *Node) {
	node = new(Node)
	node.ID = "3"
	node.Name = "Code"
	node.Description = "代码执行节点"
	node.IconSvg = icons.Code
	node.Slug = constant.NodeObjectSlugCode
	node.Language = "python"
	node.Code = defaultPythonCode
	node.TimeoutSeconds = defaultTimeoutSeconds
	node.Inputs = &base.Inputs{Data: []base.Input{}}
	node.Outputs = &base.Outputs{
		Data: []base.Output{},
	}
	return
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	go func() {
		defer cancel()
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}

		lang := strings.TrimSpace(node.Language)
		code := node.Code
		legacy := strings.TrimSpace(code) == ""
		if legacy {
			code = nodeutils.GetInputString(node.Inputs, "code")
		}
		// The factory defaults to Python even on old graphs with language in inputs.
		if lang == "" || (legacy && lang == "python") {
			if v := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "language")); v != "" {
				lang = v
			}
		}
		timeout := node.resolveTimeout()

		params := node.inputsToMap()
		args := map[string]any{
			"params": params,
		}
		ret, stderr, err := executeCode(ctx, lang, code, args, timeout)
		if err != nil {
			finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
			return
		}
		if stderr != "" {
			setOrAppendOutput(out, "stderr", stderr)
		}

		if obj, ok := ret.(map[string]any); ok {
			for k, v := range obj {
				setOrAppendOutput(out, k, v)
			}
			for k, v := range flattenLeafObject(obj) {
				if !node.ReturnFields[k] {
					setOrAppendOutput(out, k, v)
				}
			}
		}

		finalCh <- base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: out,
			Error:   "",
		}
	}()

	return base.NodeRunResult{
		Events: events,
		Final:  func() base.FinalResult { return <-finalCh },
		Cancel: cancel,
	}
}

func (node *Node) resolveTimeout() int {
	timeout := node.TimeoutSeconds
	if timeout <= 0 {
		if raw, ok := nodeutils.GetInputValue(node.Inputs, "timeout_seconds"); ok {
			switch t := raw.(type) {
			case int:
				timeout = t
			case int32:
				timeout = int(t)
			case int64:
				timeout = int(t)
			case float64:
				timeout = int(t)
			case string:
				if p, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
					timeout = p
				}
			}
		}
	}
	if timeout <= 0 {
		timeout = defaultTimeoutSeconds
	}
	if timeout > maxTimeoutSeconds {
		timeout = maxTimeoutSeconds
	}
	return timeout
}

func (node *Node) inputsToMap() map[string]any {
	out := map[string]any{}
	if node.Inputs == nil {
		return out
	}
	for i := range node.Inputs.Data {
		item := node.Inputs.Data[i]
		// Legacy graphs may still carry an input named "params".
		// Keep "params" as runtime container only, not a user input field.
		if item.Name == "params" {
			continue
		}
		out[item.Name] = item.Value
	}
	return out
}

func executeCode(ctx context.Context, language, userCode string, args map[string]any, timeoutSeconds int) (any, string, error) {
	if strings.TrimSpace(userCode) == "" {
		return nil, "", nodeutils.FieldError("code", "请填写 Python 代码")
	}
	if !strings.EqualFold(language, "python") && !strings.EqualFold(language, "py") {
		return nil, "", nodeutils.FieldError("language", "隔离沙箱仅支持 Python")
	}
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, "", errors.New("代码节点的输入无法转换为 JSON")
	}

	// The sandbox enforces the script timeout and reserves separate time to
	// confirm cleanup. Pass through workflow cancellation during either phase.
	resp, err := sandbox.Execute(ctx, sandbox.Request{
		Code: userCode, ArgsJSON: payload, Timeout: time.Duration(timeoutSeconds) * time.Second,
	})
	// Neither the serialized graph nor its parameters can select an execution
	// backend. Never return transport details or partial output on failure.
	switch {
	case errors.Is(err, sandbox.ErrCleanup):
		return nil, "", errors.New("无法确认隔离沙箱已清理，请联系管理员")
	case ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		return nil, "", nodeutils.FieldError("timeout_seconds", fmt.Sprintf("代码执行超时，时限为 %d 秒", timeoutSeconds))
	case ctx.Err() == context.Canceled || errors.Is(err, context.Canceled):
		return nil, "", context.Canceled
	case errors.Is(err, sandbox.ErrUnavailable):
		return nil, "", errors.New("隔离沙箱未配置或不可用，请联系管理员")
	case errors.Is(err, sandbox.ErrInvalidRequest):
		return nil, "", nodeutils.FieldError("code", "请检查代码内容及输入大小")
	case errors.Is(err, sandbox.ErrOutputLimit):
		return nil, "", errors.New("代码执行结果超过沙箱输出上限")
	case err != nil:
		return nil, "", errors.New("隔离沙箱执行失败，请检查代码和输入")
	}
	var result any
	if json.Unmarshal(resp.ResultJSON, &result) != nil {
		return nil, "", errors.New("隔离沙箱返回的结果不是有效的 JSON")
	}
	return result, strings.TrimSpace(resp.Stderr), nil
}

func flattenLeafObject(obj map[string]any) map[string]any {
	out := map[string]any{}
	var visit func(v any)
	visit = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				if _, exists := out[k]; !exists {
					switch child.(type) {
					case map[string]any:
						visit(child)
					default:
						out[k] = child
						visit(child)
					}
				} else {
					visit(child)
				}
			}
		case []any:
			for i := range t {
				visit(t[i])
			}
		}
	}
	visit(obj)
	return out
}

func inferParameterType(v any) constant.ParameterType {
	switch t := v.(type) {
	case nil:
		return constant.ParameterTypeString
	case string:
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

func setOrAppendOutput(outs *base.Outputs, name string, value any) {
	if outs == nil {
		return
	}
	for i := range outs.Data {
		if outs.Data[i].Name == name {
			outs.Data[i].Type = inferParameterType(value)
			tmp := any(value)
			outs.Data[i].Value = &tmp
			return
		}
	}
	tmp := any(value)
	outs.Data = append(outs.Data, base.Output{
		Name:  name,
		Type:  inferParameterType(value),
		Value: &tmp,
	})
}
