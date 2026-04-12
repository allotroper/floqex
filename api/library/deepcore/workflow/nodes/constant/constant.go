package constant

import (
	"sync"
	"github.com/allotroper/floqex/api/library/config"
)

type ParameterType string

const (
	ParameterTypeString ParameterType = "string"
	ParameterTypeInt    ParameterType = "int"
	ParameterTypeFloat  ParameterType = "float"
	ParameterTypeBool   ParameterType = "bool"
	ParameterTypeArray  ParameterType = "array"
	ParameterTypeObject ParameterType = "object"
)

type NodeObjectSlug string

const (
	NodeObjectSlugStart             NodeObjectSlug = "start"
	NodeObjectSlugLLM               NodeObjectSlug = "llm"
	NodeObjectSlugCode              NodeObjectSlug = "code"
	NodeObjectSlugConversation      NodeObjectSlug = "conversation"
	NodeObjectSlugMessage           NodeObjectSlug = "message"
	NodeObjectSlugKnowledgeBase     NodeObjectSlug = "knowledge_base"
	NodeObjectSlugIntentRecognition NodeObjectSlug = "intent_recognition"
	NodeObjectSlugOutputMessage     NodeObjectSlug = "output_message"
	NodeObjectSlugMemoryWrite       NodeObjectSlug = "memory_write"
	NodeObjectSlugMemoryRead        NodeObjectSlug = "memory_read"
)

type AppConfig struct {
	MainUrl string
}

var (
	appInstance *AppConfig
	once        sync.Once
)

func GetApp() *AppConfig {
	once.Do(func() {
		appInstance = &AppConfig{
			MainUrl: config.GetString("deepcore.workflow.node_main_url"),
		}
	})
	return appInstance
}
