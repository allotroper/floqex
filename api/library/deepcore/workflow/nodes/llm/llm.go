package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	inferencePb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/prompt"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
	"github.com/allotroper/floqex/api/library/grpc"
)

type Node struct {
	base.Node

	ProviderConfig ProviderConfig                 `json:"provider_config"`
	ModelParams    ModelParams                    `json:"model_params"`
	SystemPrompt   string                         `json:"system_prompt"`
	UserPrompt     string                         `json:"user_prompt"`
	PromptTemplate []prompt.ChatCompletionMessage `json:"prompt_template"`
	Vision         struct {
		Enable  bool `json:"enable"`
		Configs struct {
			Resolution string   `json:"resolution"`
			Variables  []string `json:"variables"`
		}
	}
	OutputStructStandard struct {
		Enable     bool `json:"enable"`
		Properties map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		}
	} `json:"output_struct_standard"`
	Retry     bool `json:"retry"`
	Exception struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
}

type ProviderConfig struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name,omitempty"`
	ModelID      string `json:"model_id"`
	ModelName    string `json:"model_name,omitempty"`
	ModelType    string `json:"model_type,omitempty"`
}

type ModelParams struct {
	Temperature    float32 `json:"temperature"`
	MaxTokens      int     `json:"max_tokens,omitempty"`
	TopP           float32 `json:"top_p,omitempty"`
	EnableThinking bool    `json:"enable_thinking,omitempty"`
}

func Create() (node *Node) {
	node = new(Node)
	node.ID = "2"
	node.Name = "LLM"
	node.Description = "大模型"
	node.IconSvg = icons.LLM
	node.Slug = constant.NodeObjectSlugLLM
	node.ModelParams = ModelParams{
		Temperature: 0.7,
		MaxTokens:   4096,
		TopP:        1,
	}
	node.Inputs = &base.Inputs{
		Data: []base.Input{
			{Name: "input", Type: constant.ParameterTypeString},
		},
	}
	node.Outputs = &base.Outputs{
		Data: []base.Output{
			{Name: "answer", Type: constant.ParameterTypeString},
		},
	}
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
		thinkingEnabled := node.ModelParams.EnableThinking
		thinkTagOpened := false
		thinkTagClosed := false
		emittedEvent := false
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

		baseUserPrompt := strings.TrimSpace(node.UserPrompt)
		inputText := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "input"))
		legacyPrompt := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "prompt"))

		userPrompt := ""
		switch {
		case baseUserPrompt != "" && inputText != "":
			userPrompt = baseUserPrompt + "\n" + inputText
		case baseUserPrompt != "":
			userPrompt = baseUserPrompt
		case legacyPrompt != "":
			userPrompt = legacyPrompt
		case inputText != "":
			userPrompt = inputText
		}
		if userPrompt == "" {
			finalCh <- base.FinalResult{
				Status:  base.RunStatusFailed,
				Inputs:  node.Inputs,
				Outputs: out,
				Error:   "missing user prompt",
			}
			return
		}

		temperature := node.ModelParams.Temperature
		if temperature == 0 {
			if _, ok := nodeutils.GetInputValue(node.Inputs, "temperature"); ok {
				temperature = nodeutils.GetInputFloat(node.Inputs, "temperature", 0)
			}
		}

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
			SystemPrompt: node.SystemPrompt,
			UserPrompt:   userPrompt,
			Prompt:       legacyPrompt,
			ModelConfigs: modelConfigs,
		}

		streamClient, err := client.ChatGenerateStreamWorker(childCtx, req)

		emitStream := func(outputName string, text string, includeInAnswerAccum bool) bool {
			if text == "" {
				return true
			}
			if !safeSend(base.Event{
				OutputName: outputName,
				Append:     text,
			}) {
				return false
			}
			if includeInAnswerAccum {
				accum.WriteString(text)
			}
			emittedEvent = true
			return true
		}
		emitAnswerAppend := func(text string) bool {
			return emitStream("answer", text, true)
		}
		emitThinkAppend := func(text string) bool {
			return emitStream("think", text, false)
		}
		openThinkTagIfNeeded := func() bool {
			if !thinkingEnabled || thinkTagOpened {
				return true
			}
			if !emitThinkAppend("<think>") {
				return false
			}
			thinkTagOpened = true
			return true
		}
		closeThinkTagIfNeeded := func() bool {
			if !thinkTagOpened || thinkTagClosed {
				return true
			}
			if !emitThinkAppend("</think>\n") {
				return false
			}
			thinkTagClosed = true
			return true
		}

		if err != nil {
			resp, unaryErr := client.ChatGenerateWorker(childCtx, req)
			if unaryErr != nil {
				finalCh <- base.FinalResult{
					Status:  base.RunStatusFailed,
					Inputs:  node.Inputs,
					Outputs: out,
					Error:   unaryErr.Error(),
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
			think := strings.TrimSpace(resp.GetThink())
			if think != "" {
				if !openThinkTagIfNeeded() {
					return
				}
				if !emitThinkAppend(think) {
					return
				}
			}
			ans := resp.GetAnswer()
			if strings.TrimSpace(ans) != "" {
				if !closeThinkTagIfNeeded() {
					return
				}
				if !emitAnswerAppend(ans) {
					return
				}
			}
		} else {
			streamAnswerAppended := false
			streamThinkAppended := false
			for {
				resp, recvErr := streamClient.Recv()
				if recvErr == io.EOF {
					break
				}
				if recvErr != nil {
					finalCh <- base.FinalResult{
						Status:  base.RunStatusFailed,
						Inputs:  node.Inputs,
						Outputs: out,
						Error:   recvErr.Error(),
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

				appendText := resp.GetAppend()
				if appendText != "" {
					streamAnswerAppended = true
				}
				thinkChunk := resp.GetThinkAppend()
				if thinkChunk != "" {
					streamThinkAppended = true
				}

				if thinkChunk == "" && resp.GetDone() && resp.GetThink() != "" && !streamThinkAppended {
					thinkChunk = resp.GetThink()
				}

				if thinkChunk != "" {
					if !openThinkTagIfNeeded() {
						return
					}
					if !emitThinkAppend(thinkChunk) {
						return
					}
				}
				if appendText == "" && resp.GetDone() && resp.GetAnswer() != "" && !streamAnswerAppended {
					appendText = resp.GetAnswer()
				}
				if appendText == "" {
					continue
				}

				if !closeThinkTagIfNeeded() {
					return
				}
				if !emitAnswerAppend(appendText) {
					return
				}
			}
		}
		if !closeThinkTagIfNeeded() {
			return
		}

		if !emittedEvent {
			fallback := accum.String()
			if strings.TrimSpace(fallback) != "" {
				_ = emitStream("answer", fallback, false)
			}
		}

		v := any(accum.String())
		if o := nodeutils.FindOutput(out, "answer"); o != nil {
			nodeutils.SetOutputValue(o, v)
		} else {
			out.Data = append(out.Data, base.Output{
				Name:  "answer",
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
