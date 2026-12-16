package intent_recognition

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

type IntentMatchingItem struct {
	Intent string `json:"intent"`
	NodeID string `json:"node_id"`
}

type ModelParams = modelbase.ChatParams

type Node struct {
	base.Node

	ProviderConfig ProviderConfig       `json:"provider_config"`
	ModelParams    ModelParams          `json:"model_params"`
	SystemPrompt   string               `json:"system_prompt"`
	IntentMatching []IntentMatchingItem `json:"intent_matching"`
	RequireMatch   bool                 `json:"require_match,omitempty"`

	Retry     bool `json:"retry"`
	Exception struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
}

const builtInSystemPrompt = `你是一个意图识别助手。你的任务是根据用户输入，从预定义的意图列表中选出最匹配的意图，并返回该意图对应的节点 ID（node_id）。

**重要规则：**
1. 你必须从下方「意图与节点 ID 映射表」中精确选择一个最匹配的意图
2. 你的回复必须且仅能是**该意图对应的 node_id 字符串**，不要返回意图名称、不要解释、不要加引号、不要有任何其他字符
3. 如果无法匹配任何意图，返回空字符串

请根据用户输入，输出匹配的 node_id。`

type ProviderConfig struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name,omitempty"`
	ModelID      string `json:"model_id"`
	ModelName    string `json:"model_name,omitempty"`
	ModelType    string `json:"model_type,omitempty"`
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "intent_recognition"
	node.Name = "意图识别"
	node.Description = "基于大模型识别用户意图，将 query 分类到预设的意图之一"
	node.IconSvg = icons.IntentRecognition
	node.Slug = constant.NodeObjectSlugIntentRecognition
	node.ModelParams = modelbase.DefaultChatParams()
	node.Inputs = &base.Inputs{Data: []base.Input{
		{Name: "query", Type: constant.ParameterTypeString},
	}}
	node.Outputs = &base.Outputs{Data: []base.Output{
		{Name: "matched_node_id", Type: constant.ParameterTypeString},
	}}
	return
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) buildIntentPrompt() string {
	var sb strings.Builder
	sb.WriteString(builtInSystemPrompt)

	supplement := strings.TrimSpace(node.SystemPrompt)
	if supplement != "" {
		sb.WriteString("\n\n--- 补充说明（可帮助更准确匹配）---\n")
		sb.WriteString(supplement)
	}

	if len(node.IntentMatching) == 0 {
		return sb.String()
	}

	sb.WriteString("\n\n--- 意图与节点 ID 映射表（必须从中选择，返回 node_id）---\n")
	for _, item := range node.IntentMatching {
		intent := strings.TrimSpace(item.Intent)
		nodeID := strings.TrimSpace(item.NodeID)
		if intent != "" && nodeID != "" {
			sb.WriteString(fmt.Sprintf("- 意图「%s」 → node_id: %s\n", intent, nodeID))
		}
	}
	sb.WriteString("\n请根据用户输入，输出匹配的 node_id。")
	return sb.String()
}

var thinkTagPattern = regexp.MustCompile(`(?is)<think>.*?</think>`)

func (node *Node) normalizeMatchedNodeID(raw string) string {
	cleaned := thinkTagPattern.ReplaceAllString(raw, "")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}

	allowed := make(map[string]struct{}, len(node.IntentMatching))
	for _, item := range node.IntentMatching {
		id := strings.TrimSpace(item.NodeID)
		if id != "" {
			allowed[id] = struct{}{}
		}
	}
	lines := strings.Split(cleaned, "\n")
	for _, line := range lines {
		t := strings.TrimSpace(strings.Trim(line, "`"))
		if _, ok := allowed[t]; ok {
			return t
		}
	}

	if node.RequireMatch {
		return ""
	}
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(strings.Trim(lines[i], "`"))
		if t != "" {
			return t
		}
	}
	return ""
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan base.Event, 1)
	finalCh := make(chan base.FinalResult, 1)
	go func() {
		defer cancel()
		defer close(events)
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}
		answer, err := node.recognize(ctx)
		if err != nil {
			finalCh <- nodeutils.FailFromError(node.Inputs, out, err)
			return
		}
		matched := node.normalizeMatchedNodeID(answer)
		if node.RequireMatch && matched == "" {
			finalCh <- nodeutils.FailResult(node.Inputs, out, "意图识别未返回有效的目标节点")
			return
		}
		if strings.TrimSpace(answer) != "" {
			events <- base.Event{OutputName: "matched_node_id", Append: answer}
		}
		nodeutils.SetStringOutput(out, "matched_node_id", matched)
		finalCh <- base.FinalResult{Status: base.RunStatusSuccess, Inputs: node.Inputs, Outputs: out}
	}()
	return base.NodeRunResult{Events: events, Final: func() base.FinalResult { return <-finalCh }, Cancel: cancel}
}

func (node *Node) recognize(ctx context.Context) (string, error) {
	query := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "query"))
	if query == "" {
		return "", nodeutils.FieldError("inputs.query", "missing required parameter: query")
	}
	if len(node.IntentMatching) == 0 {
		return "", nodeutils.FieldError("intent_matching", "intent_matching is required and must not be empty")
	}
	for i, item := range node.IntentMatching {
		if strings.TrimSpace(item.Intent) == "" || strings.TrimSpace(item.NodeID) == "" {
			return "", nodeutils.FieldError(fmt.Sprintf("intent_matching.%d", i), fmt.Sprintf("intent_matching[%d] must have both intent and node_id", i))
		}
	}
	req, err := providerSvc.NewChatRequest(ctx, node.WorkspaceID, node.ProviderConfig.ProviderID, node.ProviderConfig.ModelID, node.ModelParams)
	if err != nil {
		return "", nodeutils.ModelError(err, "provider_config", node.ProviderConfig.ProviderID, node.ProviderConfig.ModelID)
	}
	req.SystemPrompt = node.buildIntentPrompt()
	req.UserPrompt = query
	resp, err := providerSvc.GenerateChat(ctx, req)
	if err != nil {
		return "", err
	}
	return resp.GetAnswer(), nil
}
