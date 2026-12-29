package llm

import (
	"context"
	"errors"
	"strings"

	inferencePb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/app/services/skills"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/prompt"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

// ImageLoader is installed only on a disposable, authorized run graph.
type ImageLoader func(context.Context) ([]*inferencePb.ImageInput, error)

type Node struct {
	ImageSource  *base.AttachmentSource         `json:"image_source,omitempty"`
	FileSource   *base.AttachmentSource         `json:"file_source,omitempty"`
	LoadFiles    func() *attachments.FileAccess `json:"-"`
	Files        *attachments.FileAccess        `json:"-"`
	LoadImages   ImageLoader                    `json:"-"`
	PromptImages bool                           `json:"-"`
	base.Node

	ReceiveFiles     *bool            `json:"receive_files,omitempty"`
	ReceiveDocuments bool             `json:"receive_documents,omitempty"`
	ProviderConfig   ProviderConfig   `json:"provider_config"`
	ModelParams      ModelParams      `json:"model_params"`
	SystemPrompt     string           `json:"system_prompt"`
	UserPrompt       string           `json:"user_prompt"`
	SkillBindings    []skills.Binding `json:"skill_bindings,omitempty"`
	pinnedSkills     []skills.Binding
	PromptTemplate   []prompt.ChatCompletionMessage `json:"prompt_template"`
	Vision           struct {
		Source  string `json:"source,omitempty"`
		Enable  bool   `json:"enable"`
		Configs struct {
			Resolution string   `json:"resolution"`
			Variables  []string `json:"variables"`
		}
	} `json:"vision"`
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

type ModelParams = modelbase.ChatParams

func Create() (node *Node) {
	node = new(Node)
	node.ID = "2"
	node.Name = "LLM"
	node.Description = "大模型"
	node.IconSvg = icons.LLM
	node.Slug = constant.NodeObjectSlugLLM
	node.ModelParams = modelbase.DefaultChatParams()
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

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan base.Event, 32)
	finalCh := make(chan base.FinalResult, 1)
	go func() {
		defer cancel()
		defer close(events)
		out := node.Outputs
		if out == nil {
			out = &base.Outputs{}
		}
		answer, err := node.generate(ctx, events)
		if err != nil {
			result := nodeutils.FailFromError(node.Inputs, out, err)
			if providerSvc.IsModelOutputLimit(err) {
				result.ErrorCode = providerSvc.ModelOutputLimitCode
				result.Error = "模型输出达到上限，请提高最大输出长度或缩小任务范围。"
			}
			finalCh <- result
			return
		}
		nodeutils.SetStringOutput(out, "answer", answer)
		finalCh <- base.FinalResult{Status: base.RunStatusSuccess, Inputs: node.Inputs, Outputs: out}
	}()
	return base.NodeRunResult{Events: events, Final: func() base.FinalResult { return <-finalCh }, Cancel: cancel}
}

func (node *Node) AcceptsImages() bool {
	return node.PromptImages || node.ImageSource != nil || node.Vision.Enable && node.Vision.Source == "turn.attachments"
}

func (node *Node) AcceptsFiles() bool {
	if node.FileSource != nil || node.LoadFiles != nil {
		return true
	}
	if node.ReceiveFiles != nil {
		return *node.ReceiveFiles
	}
	return node.ReceiveDocuments
}

func (node *Node) generate(ctx context.Context, events chan<- base.Event) (string, error) {
	// Read the selected subset only after the upstream reader has finished.
	// A skipped or empty reader must never grant access to the whole turn.
	if node.FileSource != nil || node.LoadFiles != nil {
		local := *node
		local.Files = nil
		if node.LoadFiles != nil {
			local.Files = node.LoadFiles()
		}
		node = &local
	}
	userPrompt := strings.TrimSpace(node.UserPrompt)
	input := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "input"))
	legacyPrompt := strings.TrimSpace(nodeutils.GetInputString(node.Inputs, "prompt"))
	switch {
	case userPrompt != "" && input != "":
		userPrompt += "\n" + input
	case userPrompt == "" && legacyPrompt != "":
		userPrompt = legacyPrompt
	case userPrompt == "":
		userPrompt = input
	}
	imagesRequested := node.LoadImages != nil && node.AcceptsImages()

	params := node.ModelParams
	if params.Temperature == nil {
		if _, ok := nodeutils.GetInputValue(node.Inputs, "temperature"); ok {
			params.Temperature = new(nodeutils.GetInputFloat(node.Inputs, "temperature", 0))
		}
	}
	var images []*inferencePb.ImageInput
	systemPrompt, err := node.systemPrompt(ctx)
	if err != nil {
		return "", err
	}
	if imagesRequested {
		images, err = node.LoadImages(ctx)
		if err != nil || len(images) == 0 && node.ImageSource == nil && !node.PromptImages {
			return "", errors.New("读取本轮图片失败，请检查文件权限和有效期")
		}
	}
	if userPrompt == "" && len(images) == 0 && node.Files == nil {
		return "", nodeutils.FieldError("user_prompt", "missing user prompt")
	}
	if node.Files != nil {
		return node.generateWithFiles(ctx, events, systemPrompt, userPrompt, images, params)
	}
	req, err := providerSvc.NewChatRequest(ctx, node.WorkspaceID, node.ProviderConfig.ProviderID, node.ProviderConfig.ModelID, params)
	if err != nil {
		return "", nodeutils.ModelError(err, "provider_config", node.ProviderConfig.ProviderID, node.ProviderConfig.ModelID)
	}
	req.Images = images
	req.SystemPrompt = systemPrompt
	req.UserPrompt = userPrompt
	req.Prompt = legacyPrompt

	emit := func(name, text string) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case events <- base.Event{OutputName: name, Append: text}:
			return nil
		}
	}
	var answer strings.Builder
	thinking, thoughtSent := false, false
	consume := func(resp *inferencePb.ChatGenerateWorkerResponse) error {
		done := resp.GetDone()
		thought, chunk := resp.GetThinkAppend(), resp.GetAppend()
		if done {
			if thought == "" && !thoughtSent {
				thought = resp.GetThink()
			}
			if chunk == "" && answer.Len() == 0 {
				chunk = resp.GetAnswer()
			}
		}
		if params.EnableThinking && thought != "" {
			if !thinking {
				if err := emit("think", "<think>"); err != nil {
					return err
				}
				thinking = true
			}
			if err := emit("think", thought); err != nil {
				return err
			}
			thoughtSent = true
		}
		if thinking && (chunk != "" || done) {
			if err := emit("think", "</think>\n"); err != nil {
				return err
			}
			thinking = false
		}
		if chunk != "" {
			if err := emit("answer", chunk); err != nil {
				return err
			}
			answer.WriteString(chunk)
		}
		if done && resp.GetAnswer() != "" && resp.GetAnswer() != answer.String() {
			return errors.New("inference final answer differs from its stream")
		}
		return nil
	}
	if err := providerSvc.StreamChat(ctx, req, consume); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if strings.TrimSpace(answer.String()) == "" {
		return "", errors.New("inference returned an empty answer")
	}
	return answer.String(), nil
}
