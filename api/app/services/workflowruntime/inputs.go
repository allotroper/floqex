package workflowruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"unicode"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/file_read"
)

type declaration struct {
	Field
	Value json.RawMessage `json:"value"`
}

type Start struct {
	AcceptsImages    bool
	AcceptsFiles     bool
	AcceptsDocuments bool
	Stream           bool
	Async            bool
	Fields           []declaration
	FileFields       []FileField
}

// Read just the start declaration, without constructing executable nodes in
// the catalog. Older releases used outputs.data for these same parameters.
func PublishedStart(snapshot []byte) (*Start, error) {
	var release struct {
		Workflow struct {
			Graph struct {
				Nodes []struct {
					ID               string                 `json:"id"`
					Source           *base.AttachmentSource `json:"attachment_source"`
					DatasetType      string                 `json:"dataset_type"`
					ImageQueryMode   string                 `json:"image_query_mode"`
					ImageQuerySource *base.AttachmentSource `json:"image_query_source"`
					Operation        string                 `json:"operation"`
					TextOnlyOutput   bool                   `json:"text_only_output"`
					IncludeImages    *bool                  `json:"include_images"`
					IncludeFiles     *bool                  `json:"include_files"`
					ReceiveFiles     *bool                  `json:"receive_files"`
					ReceiveDocuments bool                   `json:"receive_documents"`
					Vision           struct {
						Enable bool
						Source string
					} `json:"vision"`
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
	var result *Start
	var startID string
	var imageSearches []base.AttachmentSource
	readers := make(fileReaders)
	readerIDs := make(map[string]bool)
	for _, node := range release.Workflow.Graph.Nodes {
		if node.Slug == "file_read" {
			readerIDs[node.ID] = true
		}
	}
	acceptsImages, acceptsFiles, acceptsDocuments := false, false, false
	for _, node := range release.Workflow.Graph.Nodes {
		if node.Slug == "llm" {
			acceptsImages = acceptsImages || node.Vision.Enable && node.Vision.Source == "turn.attachments"
			receivesFiles := node.ReceiveDocuments
			if node.ReceiveFiles != nil {
				receivesFiles = *node.ReceiveFiles
			}
			acceptsDocuments = acceptsDocuments || node.ReceiveDocuments && receivesFiles
			acceptsFiles = acceptsFiles || receivesFiles
		}
		if node.Slug == "file_read" {
			reader := file_read.Create()
			reader.Operation = node.Operation
			reader.TextOnlyOutput = node.TextOnlyOutput
			reader.IncludeImages, reader.IncludeFiles = node.IncludeImages, node.IncludeFiles
			images, files := reader.ReadsImages(), reader.ReadsFiles()
			if !images && !files && !reader.IsDisabled() {
				return nil, ErrConfiguration
			}
			if images || files {
				readers.add(node.Source, reader)
			}
			acceptsImages = acceptsImages || images && (node.Source == nil || !readerIDs[node.Source.NodeID])
			acceptsFiles = acceptsFiles || files
		}
		if node.Slug == "knowledge_base" && node.DatasetType == "image" && node.ImageQueryMode == "image" {
			if node.ImageQuerySource == nil {
				return nil, ErrConfiguration
			}
			imageSearches = append(imageSearches, *node.ImageQuerySource)
		}
		if node.Slug != "start" {
			continue
		}
		if result != nil || (node.Stream && node.Async) {
			return nil, ErrConfiguration
		}
		startID = node.ID
		result = &Start{Stream: node.Stream, Async: node.Async}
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
			switch constant.ParameterType(f.Type) {
			case constant.ParameterTypeFile, constant.ParameterTypeFileList:
				result.FileFields = append(result.FileFields, FileField{Field: Field{Name: f.Name, Type: f.Type}})
				continue
			case "":
				f.Type = string(constant.ParameterTypeString)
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
	for _, source := range imageSearches {
		valid := false
		if source.NodeID == startID {
			for _, field := range result.FileFields {
				if field.Name == source.Field && field.Type == string(constant.ParameterTypeFile) {
					valid = true
					break
				}
			}
		}
		if !valid {
			return nil, ErrConfiguration
		}
		readers.addImage(source)
		acceptsImages = true
	}
	result.FileFields = readers.bound(startID, result.FileFields)
	result.AcceptsImages = acceptsImages
	result.AcceptsFiles = acceptsFiles
	result.AcceptsDocuments = acceptsDocuments
	return result, nil
}

// InputError contains a field name and the expected shape, never its value.
type InputError string

func (e InputError) Error() string { return string(e) }

func (start *Start) customInputs(values map[string]any) (*base.Inputs, error) {
	values = maps.Clone(values)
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
		v, ok := base.TypedParameter(constant.ParameterType(f.Type), value)
		if !ok {
			if !supplied {
				return nil, ErrConfiguration
			}
			return nil, InputError(fmt.Sprintf("请检查 inputs.%s 的值，类型应为 %s", f.Name, f.Type))
		}
		inputs.Data = append(inputs.Data, base.Input{Name: f.Name, Type: constant.ParameterType(f.Type), Value: v})
	}
	for name := range values {
		return nil, InputError(fmt.Sprintf("当前工作流不接受 inputs 中的字段 %.80q", name))
	}
	return inputs, nil
}

// ValidateInputs checks values using the same rules as snapshot binding.
// Defaults are private and are applied only when preparing the actual graph.
func ValidateInputs(spec Spec, inputs map[string]any) error {
	start := Start{}
	for _, f := range spec.Inputs {
		f.Required = f.Required && !f.HasDefault
		f.HasDefault = false
		start.Fields = append(start.Fields, declaration{Field: f})
	}
	_, err := start.customInputs(inputs)
	return err
}
