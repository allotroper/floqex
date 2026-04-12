package base

import (
	"encoding/json"
	"reflect"

	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
)

type Credential struct {
	Host      string `json:"host" type:"url" base:"credential"`
	SecretKey string `json:"secret_key" type:"string" base:"credential"`
}

type Model struct {
	Name string `json:"model_name" type:"string" base:"model"`
	Type string `json:"model_type" type:"provider_type" base:"model"`
}

type BaseProvider struct {
	Credential `base:"credential"`
	Model      `base:"model"`
}

func FlatMap(data interface{}, args ...string) map[string]interface{} {
	result := make(map[string]interface{})
	v := reflect.ValueOf(data)

	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	t := v.Type()

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		val := v.Field(i)

		if field.Anonymous && val.Kind() == reflect.Struct {
			subMap := FlatMap(val.Interface(), args...)
			for k, v := range subMap {
				result[k] = v
			}
			continue
		}

		if len(args) > 0 {
			baseTag := field.Tag.Get("base")
			if baseTag != args[0] {
				continue
			}
		}

		jsonTag := field.Tag.Get("json")
		if jsonTag != "" && jsonTag != "-" {
			result[jsonTag] = val.Interface()
		}
	}
	return result
}

func (p *BaseProvider) GetConfig() map[string]interface{} {
	return FlatMap(p)
}

func (p *BaseProvider) GetCredential() map[string]interface{} {
	return FlatMap(p, constant.CREDENTIAL)
}

func (p *BaseProvider) GetModel() map[string]interface{} {
	return FlatMap(p, constant.MODEL)
}

// MergeModelConfigs merges common runtime model params into model configs JSON.
// It keeps original configs when JSON parsing/marshalling fails.
func MergeModelConfigs(modelConfigs string, temperature float32, maxTokens int, topP float32, enableThinking bool) string {
	var cfgMap map[string]any
	if modelConfigs != "" && modelConfigs != "null" {
		if err := json.Unmarshal([]byte(modelConfigs), &cfgMap); err != nil {
			return modelConfigs
		}
	}
	if cfgMap == nil {
		cfgMap = make(map[string]any)
	}
	if maxTokens > 0 {
		cfgMap["max_tokens"] = maxTokens
	}
	if temperature > 0 {
		cfgMap["temperature"] = temperature
	}
	if topP > 0 {
		cfgMap["top_p"] = topP
	}

	cfgMap["enable_thinking"] = enableThinking

	data, err := json.Marshal(cfgMap)
	if err != nil {
		return modelConfigs
	}
	return string(data)
}
