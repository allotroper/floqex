package external

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/services/apikey"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"gorm.io/gorm"
)

// Only the declaration is public. Values and other node configuration stay
// in the release, including when this is returned to an external API key.
type InputField struct {
	Name       string                 `json:"name"`
	Type       constant.ParameterType `json:"type"`
	Required   bool                   `json:"required"`
	HasDefault bool                   `json:"has_default,omitempty"`
}

type Agent struct {
	apikey.App
	Stream      bool         `json:"stream"`
	Async       bool         `json:"async,omitempty"`
	InputFields []InputField `json:"input_fields,omitempty"`
}

func PublishedAgents(db *gorm.DB, workspaceID string, ids []string) ([]Agent, error) {
	rows, err := apikey.PublishedReleases(db, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	agents := make([]Agent, len(rows))
	for i, row := range rows {
		agents[i].App = row.App
		// A malformed release must not block managing or revoking keys.
		if row.Mode == core_app.AppModeHarness {
			var config struct {
				Stream bool `json:"stream"`
				Async  bool `json:"async"`
			}
			if json.Unmarshal([]byte(row.HarnessSnapshot), &config) == nil && !(config.Stream && config.Async) {
				agents[i].Stream = config.Stream
				agents[i].Async = config.Async
			}
		} else if start, err := publishedStart(row.OverrideConfigs); err == nil {
			agents[i].Stream = start.Stream
			agents[i].Async = start.Async
			for _, f := range start.Fields {
				agents[i].InputFields = append(agents[i].InputFields, f.InputField)
			}
		}
	}
	return agents, nil
}

type declaration struct {
	InputField
	Value json.RawMessage `json:"value"`
}

type startConfig struct {
	Stream bool
	Async  bool
	Fields []declaration
}

// Read just the start declaration, without constructing executable nodes in
// the catalog. Older releases used outputs.data for these same parameters.
func publishedStart(snapshot []byte) (*startConfig, error) {
	var release struct {
		Workflow struct {
			Graph struct {
				Nodes []struct {
					Slug    string          `json:"slug"`
					Stream  bool            `json:"stream"`
					Async   bool            `json:"async"`
					Inputs  json.RawMessage `json:"inputs"`
					Outputs json.RawMessage `json:"outputs"`
				} `json:"nodes"`
			} `json:"graph"`
		} `json:"workflow"`
	}
	if err := json.Unmarshal(snapshot, &release); err != nil {
		return nil, ErrConfiguration
	}
	var result *startConfig
	for _, node := range release.Workflow.Graph.Nodes {
		if node.Slug != "start" {
			continue
		}
		if result != nil || (node.Stream && node.Async) {
			return nil, ErrConfiguration
		}
		result = &startConfig{Stream: node.Stream, Async: node.Async}
		var params struct {
			Data []declaration `json:"data"`
		}
		for _, raw := range []json.RawMessage{node.Inputs, node.Outputs} {
			if len(raw) != 0 && json.Unmarshal(raw, &params) != nil {
				return nil, ErrConfiguration
			}
			if len(params.Data) != 0 {
				break
			}
		}
		seen := make(map[string]bool, len(params.Data))
		for _, f := range params.Data {
			if f.Name == "text" || f.Name == "conversation_id" || strings.TrimSpace(f.Name) == "" {
				continue
			}
			if seen[f.Name] || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 || strings.ContainsAny(f.Name, "{}") {
				return nil, ErrConfiguration
			}
			seen[f.Name] = true
			switch f.Type {
			case "":
				f.Type = constant.ParameterTypeString
			case constant.ParameterTypeString, constant.ParameterTypeInt, constant.ParameterTypeBool,
				constant.ParameterTypeFloat, constant.ParameterTypeArray, constant.ParameterTypeObject:
			default:
				return nil, ErrConfiguration
			}
			// The editor initializes fields of every type with an empty string.
			f.HasDefault = len(f.Value) != 0 && string(f.Value) != "null" && string(f.Value) != `""`
			f.Required = f.Required && !f.HasDefault
			result.Fields = append(result.Fields, f)
		}
	}
	if result == nil {
		return nil, ErrConfiguration
	}
	return result, nil
}

// InputError contains a field name and the expected shape, never its value.
type InputError string

func (e InputError) Error() string { return string(e) }

func parseInputs(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil, InputError("inputs 必须是 JSON 对象")
	}
	values := make(map[string]any)
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, InputError("请检查 inputs 字段名")
		}
		if _, duplicate := values[name]; duplicate {
			return nil, InputError(fmt.Sprintf("inputs 中的字段 %.80q 重复", name))
		}
		var value any
		if d.Decode(&value) != nil {
			return nil, InputError("请检查 inputs 字段值")
		}
		values[name] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, InputError("请检查 inputs 对象")
	}
	return values, nil
}

func typedValue(t constant.ParameterType, value any) (any, bool) {
	switch t {
	case constant.ParameterTypeString:
		v, ok := value.(string)
		return v, ok && !strings.ContainsRune(v, 0)
	case constant.ParameterTypeInt:
		if n, ok := value.(json.Number); ok {
			v, err := n.Int64()
			return v, err == nil && v > -(1<<53) && v < 1<<53
		}
	case constant.ParameterTypeFloat:
		if n, ok := value.(json.Number); ok {
			v, err := n.Float64()
			return v, err == nil
		}
	case constant.ParameterTypeBool:
		v, ok := value.(bool)
		return v, ok
	case constant.ParameterTypeArray:
		v, ok := value.([]any)
		return v, ok
	case constant.ParameterTypeObject:
		v, ok := value.(map[string]any)
		return v, ok
	}
	return nil, false
}

func (start *startConfig) customInputs(values map[string]any) (*base.Inputs, error) {
	inputs := &base.Inputs{}
	for _, f := range start.Fields {
		value, supplied := values[f.Name]
		if supplied {
			delete(values, f.Name)
		} else if f.Required {
			return nil, InputError(fmt.Sprintf("缺少必填参数 inputs.%s", f.Name))
		} else if f.HasDefault {
			d := json.NewDecoder(bytes.NewReader(f.Value))
			d.UseNumber()
			if d.Decode(&value) != nil {
				return nil, ErrConfiguration
			}
		} else {
			continue
		}
		v, ok := typedValue(f.Type, value)
		if !ok {
			if !supplied {
				return nil, ErrConfiguration
			}
			return nil, InputError(fmt.Sprintf("请检查 inputs.%s 的值，类型应为 %s", f.Name, f.Type))
		}
		inputs.Data = append(inputs.Data, base.Input{Name: f.Name, Type: f.Type, Value: v})
	}
	for name := range values {
		return nil, InputError(fmt.Sprintf("当前工作流不接受 inputs 中的字段 %.80q", name))
	}
	return inputs, nil
}
