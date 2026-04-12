package model_provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/openai"
)

type Provider interface {
	Validate(base string) error
	GetConfig() map[string]interface{}
	GetCredential() map[string]interface{}
	GetModel() map[string]interface{}
}

func Plates(base string) map[string]map[string][]string {
	providers := map[string]any{
		"openai": openai.OpenAIProvider{},
	}

	result := make(map[string]map[string][]string)

	for name, provider := range providers {
		fieldTypes := make(map[string][]string)
		t := reflect.TypeOf(provider)
		processStructFields(t, base, fieldTypes)
		result[name] = fieldTypes
	}

	return result
}

func processStructFields(t reflect.Type, base string, fieldTypes map[string][]string) {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)

		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			processStructFields(field.Type, base, fieldTypes)
			continue
		}

		if field.Type.Kind() == reflect.Struct {
			processStructFields(field.Type, base, fieldTypes)
		}

		baseTag := field.Tag.Get("base")
		if baseTag == base {
			jsonTag := field.Tag.Get("json")
			typeTag := field.Tag.Get("type")
			if jsonTag != "" && typeTag != "" {
				fieldTypes[jsonTag] = strings.Split(typeTag, ",")
			}
		}
	}
}

func ProviderTypes() []string {
	return []string{
		constant.LLM,
		constant.TextEmbedding,
		constant.Reranker,
	}
}

func ProviderNames() []string {
	return []string{
		constant.OPENAI,
	}
}

var providerRegistry = map[string]reflect.Type{
	constant.OPENAI: reflect.TypeOf(openai.OpenAIProvider{}),
}

func Register(name string, jsonData *json.RawMessage) (Provider, error) {
	t, ok := providerRegistry[name]
	if !ok {
		return nil, fmt.Errorf("unknown provider name: %s", name)
	}

	ptr := reflect.New(t).Interface()

	if jsonData != nil {
		if err := json.Unmarshal(*jsonData, ptr); err != nil {
			return nil, fmt.Errorf("unmarshal error: %w", err)
		}
	}

	provider, ok := ptr.(Provider)
	if !ok {
		return nil, fmt.Errorf("provider does not implement Provider interface: %T", ptr)
	}

	return provider, nil
}
