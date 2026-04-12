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

	inferencePb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"github.com/allotroper/floqex/api/library/grpc"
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
}

const defaultPythonCode = `def main(args: Args) -> Output:
    params = args.get("params", {})
    # 在此编写你的代码逻辑
    result = {
        "output": params,
    }
    return result
`

const defaultJavaScriptCode = `function main(args) {
    const params = args.params || {};
    // 在此编写你的代码逻辑
    const result = {
        output: params,
    };
    return result;
}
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
	events := make(chan base.Event)
	finalCh := make(chan base.FinalResult, 1)
	close(events)

	go func() {
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}

		lang := strings.TrimSpace(node.Language)
		if lang == "" {
			lang = strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "language"))
		}
		code := node.Code
		if strings.TrimSpace(code) == "" {
			code = nodeutils.GetInputString(node.Inputs, "code")
		}
		timeout := node.resolveTimeout()

		params := node.inputsToMap()
		args := map[string]any{
			"params": params,
		}
		ret, _, stderr, err := executeCode(ctx, lang, code, args, timeout)
		if strings.TrimSpace(stderr) != "" {
			setOrAppendOutput(out, "stderr", stderr)
		}
		if err != nil {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   err.Error(),
			}
			return
		}

		if obj, ok := ret.(map[string]any); ok {
			for k, v := range obj {
				setOrAppendOutput(out, k, v)
			}
			for k, v := range flattenLeafObject(obj) {
				setOrAppendOutput(out, k, v)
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
		Cancel: func() {},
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

func executeCode(ctx context.Context, language, userCode string, args map[string]any, timeoutSeconds int) (any, string, string, error) {
	if strings.TrimSpace(userCode) == "" {
		return nil, "", "", errors.New("code is empty")
	}

	normalized := normalizeLanguage(language)
	if normalized == "" {
		return nil, "", "", fmt.Errorf("unsupported language: %s", language)
	}

	payload, err := json.Marshal(args)
	if err != nil {
		return nil, "", "", fmt.Errorf("marshal args failed: %w", err)
	}

	execCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
	defer cancel()

	client := inferencePb.NewInferenceServiceClient(grpc.Connection)
	resp, err := client.CodeExecuteWorker(execCtx, &inferencePb.CodeExecuteWorkerRequest{
		Language:       normalized,
		Code:           userCode,
		ArgsJson:       string(payload),
		TimeoutSeconds: int32(timeoutSeconds),
	})
	if err != nil {
		if execCtx.Err() == context.DeadlineExceeded {
			return nil, "", "", fmt.Errorf("code execution timeout after %ds", timeoutSeconds)
		}
		return nil, "", "", err
	}
	stdout := strings.TrimSpace(resp.GetStdout())
	stderr := strings.TrimSpace(resp.GetStderr())
	if strings.TrimSpace(resp.GetError()) != "" {
		return nil, stdout, stderr, errors.New(resp.GetError())
	}
	if strings.TrimSpace(resp.GetResultJson()) == "" {
		return nil, stdout, stderr, errors.New("empty result_json from code executor")
	}
	var result any
	if err = json.Unmarshal([]byte(resp.GetResultJson()), &result); err != nil {
		return nil, stdout, stderr, fmt.Errorf("parse result_json failed: %w", err)
	}
	return result, stdout, stderr, nil
}

func normalizeLanguage(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "python", "py":
		return "python"
	case "javascript", "js", "node":
		return "javascript"
	default:
		return ""
	}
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
