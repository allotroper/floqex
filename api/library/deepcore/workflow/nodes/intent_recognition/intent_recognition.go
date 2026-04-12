package intent_recognition

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	inferencePb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"github.com/allotroper/floqex/api/library/grpc"
)

type IntentMatchingItem struct {
	Intent string `json:"intent"`
	NodeID string `json:"node_id"`
}

type ModelParams struct {
	Temperature    float32 `json:"temperature"`
	MaxTokens      int     `json:"max_tokens,omitempty"`
	TopP           float32 `json:"top_p,omitempty"`
	EnableThinking bool    `json:"enable_thinking,omitempty"`
}

type Node struct {
	base.Node

	ProviderConfig ProviderConfig       `json:"provider_config"`
	ModelParams    ModelParams          `json:"model_params"`
	SystemPrompt   string               `json:"system_prompt"`
	IntentMatching []IntentMatchingItem `json:"intent_matching"`

	Retry     bool `json:"retry"`
	Exception struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}

	accum string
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
	node.ModelParams = ModelParams{
		Temperature: 0.7,
		MaxTokens:   4096,
		TopP:        1,
	}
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

func loadProviderRuntime(providerID, modelID string) (providerName, host, secretKey, modelName, modelConfigs string, err error) {
	provider := core_provider.Get(providerID)
	if provider.ID == "" {
		err = fmt.Errorf("provider not found: %s", providerID)
		return
	}
	if !provider.IsAvailable {
		err = fmt.Errorf("provider is unavailable: %s", providerID)
		return
	}

	model := core_provider_model.Get(modelID)
	if model.ID == "" {
		err = fmt.Errorf("provider model not found: %s", modelID)
		return
	}
	if model.ProviderId != provider.ID {
		err = fmt.Errorf("provider and model mismatch: provider=%s model=%s", providerID, modelID)
		return
	}
	if !model.IsAvailable {
		err = fmt.Errorf("provider model is unavailable: %s", modelID)
		return
	}

	providerName = provider.ProviderName
	modelName = model.ModelName
	host = fmt.Sprint(provider.SecretConfigData["host"])
	modelConfigs = string(model.Configs)
	if strings.TrimSpace(modelConfigs) == "" || modelConfigs == "null" {
		if data, marshalErr := json.Marshal(model.ConfigsData); marshalErr == nil {
			modelConfigs = string(data)
		}
	}

	var secretCfg map[string]any
	if unmarshalErr := json.Unmarshal(provider.SecretConfig, &secretCfg); unmarshalErr != nil {
		err = fmt.Errorf("decode provider secret config failed: %w", unmarshalErr)
		return
	}
	secretKey = fmt.Sprint(secretCfg["secret_key"])
	if strings.TrimSpace(secretKey) == "" {
		err = fmt.Errorf("provider secret_key is empty")
		return
	}
	return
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

	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(strings.Trim(lines[i], "`"))
		if t != "" {
			return t
		}
	}
	return ""
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	events := make(chan base.Event, 32)
	finalCh := make(chan base.FinalResult, 1)
	childCtx, childCancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-ctx.Done():
			childCancel()
		case <-childCtx.Done():
		}
	}()

	out := node.Outputs
	if out == nil {
		out = &base.Outputs{}
	}

	safeSend := func(ev base.Event) bool {
		defer func() {
			if r := recover(); r != nil {
			}
		}()
		select {
		case <-childCtx.Done():
			return false
		case events <- ev:
			return true
		}
	}

	go func() {
		defer func() {
			defer func() { _ = recover() }()
			close(events)
			childCancel()
		}()

		var accum strings.Builder

		query := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "query"))
		if query == "" {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   "missing required parameter: query",
			}
			return
		}

		if len(node.IntentMatching) == 0 {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   "intent_matching is required and must not be empty",
			}
			return
		}
		for i, item := range node.IntentMatching {
			if strings.TrimSpace(item.Intent) == "" || strings.TrimSpace(item.NodeID) == "" {
				finalCh <- base.FinalResult{
					Status:  base.RunStatusFailed,
					Inputs:  node.Inputs,
					Outputs: out,
					Error:   fmt.Sprintf("intent_matching[%d] must have both intent and node_id", i),
				}
				return
			}
		}

		providerName, host, secretKey, modelName, modelConfigs, err := loadProviderRuntime(node.ProviderConfig.ProviderID, node.ProviderConfig.ModelID)
		if err != nil {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   err.Error(),
			}
			return
		}

		systemPrompt := node.buildIntentPrompt()

		temperature := node.ModelParams.Temperature

		modelConfigs = modelbase.MergeModelConfigs(
			modelConfigs,
			temperature,
			node.ModelParams.MaxTokens,
			node.ModelParams.TopP,
			node.ModelParams.EnableThinking,
		)

		client := inferencePb.NewInferenceServiceClient(grpc.Connection)
		req := &inferencePb.ChatGenerateWorkerRequest{
			Provider:     providerName,
			Host:         host,
			SecretKey:    secretKey,
			Model:        modelName,
			SystemPrompt: systemPrompt,
			UserPrompt:   query,
			ModelConfigs: modelConfigs,
		}

		resp, err := client.ChatGenerateWorker(childCtx, req)
		if err != nil {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   err.Error(),
			}
			return
		}

		if strings.TrimSpace(resp.GetError()) != "" {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   resp.GetError(),
			}
			return
		}

		ans := resp.GetAnswer()
		accum.WriteString(ans)
		if strings.TrimSpace(ans) != "" {
			_ = safeSend(base.Event{
				OutputName: "matched_node_id",
				Append:     ans,
			})
		}

		matchedNodeID := node.normalizeMatchedNodeID(accum.String())
		v := any(matchedNodeID)
		if o := nodeutils.FindOutput(out, "matched_node_id"); o != nil {
			nodeutils.SetOutputValue(o, v)
		} else {
			out.Data = append(out.Data, base.Output{
				Name:  "matched_node_id",
				Type:  constant.ParameterTypeString,
				Value: &v,
			})
		}

		finalCh <- base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  node.Inputs,
			Outputs: out,
		}
	}()

	return base.NodeRunResult{
		Events: events,
		Final:  func() base.FinalResult { return <-finalCh },
	}
}
