package base

import "context"

type ChatGenerateInput struct {
	Host         string
	SecretKey    string
	Model        string
	ModelConfigs string
	SystemPrompt string
	UserPrompt   string
	Prompt       string
}

type ChatProviderInterface interface {
	ChatGenerate(ctx context.Context, input ChatGenerateInput) (answer string, thinking string, err error)
	ChatGenerateStream(ctx context.Context, input ChatGenerateInput, onAppend func(text string) error, onThinkAppend func(text string) error) (answer string, thinking string, err error)
}
