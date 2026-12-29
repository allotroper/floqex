package file_read

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/icons"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

const OperationExtract = "extract"

type Node struct {
	base.Node
	Operation        string                                          `json:"operation,omitempty"`
	TextOnlyOutput   bool                                            `json:"text_only_output,omitempty"`
	IncludeImages    *bool                                           `json:"include_images,omitempty"`
	IncludeFiles     *bool                                           `json:"include_files,omitempty"`
	AttachmentSource *base.AttachmentSource                          `json:"attachment_source,omitempty"`
	Files            *attachments.FileAccess                         `json:"-"`
	LoadFiles        func() *attachments.FileAccess                  `json:"-"`
	Images           *attachments.ImageAccess                        `json:"-"`
	LoadImages       func(context.Context) ([]*pb.ImageInput, error) `json:"-"`

	selectionMu    sync.RWMutex
	selectedFiles  *attachments.FileAccess
	selectedText   []string
	selectedImages func(context.Context) ([]*pb.ImageInput, error)
}

func Create() *Node {
	return &Node{
		Node: base.Node{
			ID:          "file_read",
			Name:        "文件读取",
			Description: "从开始节点获取图片和文件引用，也可按需读取文件内容",
			IconSvg:     icons.MemoryRead,
			Slug:        "file_read",
			Inputs: &base.Inputs{Data: []base.Input{
				{Name: "file_id", Type: constant.ParameterTypeString},
				{Name: "ordinal", Type: constant.ParameterTypeInt},
				{Name: "filename", Type: constant.ParameterTypeString},
				{Name: "all", Type: constant.ParameterTypeBool},
				{Name: "query", Type: constant.ParameterTypeString},
				{Name: "offset", Type: constant.ParameterTypeInt},
				{Name: "limit", Type: constant.ParameterTypeInt},
			}},
			Outputs: &base.Outputs{Data: []base.Output{
				{Name: "files", Type: constant.ParameterTypeArray},
				{Name: "result", Type: constant.ParameterTypeObject},
				{Name: "results", Type: constant.ParameterTypeArray},
				{Name: "text", Type: constant.ParameterTypeString},
				{Name: "images", Type: constant.ParameterTypeArray},
			}},
		},
		Operation: "list",
	}
}

func (node *Node) Convert() base.WorkflowNode {
	node.Node.Convert()
	return node
}

func (node *Node) UnmarshalJSON(data []byte) error {
	type persistedNode Node
	if err := json.Unmarshal(data, (*persistedNode)(node)); err != nil {
		return err
	}
	if node.HasTextOnlyOutput() || node.IsDisabled() {
		node.Inputs = nil
		node.Outputs = node.DeclaredOutputs()
	}
	return nil
}

func (node *Node) DeclaredOutputs() *base.Outputs {
	if node.HasTextOnlyOutput() || node.IsDisabled() {
		return &base.Outputs{Data: []base.Output{{Name: "text", Type: constant.ParameterTypeArray}}}
	}
	outputs := &base.Outputs{}
	if node.Operation == OperationExtract && node.ReadsFiles() {
		outputs.Data = append(outputs.Data, base.Output{Name: "text", Type: constant.ParameterTypeArray})
	} else if node.ReadsFiles() && node.Operation != "attachments" {
		// Older file listings expose empty scalar text and result fields.
		outputs.Data = append(outputs.Data, base.Output{Name: "text", Type: constant.ParameterTypeString},
			base.Output{Name: "result", Type: constant.ParameterTypeObject},
			base.Output{Name: "results", Type: constant.ParameterTypeArray})
	}
	if node.ReadsImages() {
		outputs.Data = append(outputs.Data, base.Output{Name: "images", Type: constant.ParameterTypeArray})
	}
	if node.ProvidesFileReferences() {
		outputs.Data = append(outputs.Data, base.Output{Name: "files", Type: constant.ParameterTypeArray})
	}
	return outputs
}

func (node *Node) Validate() error {
	images, files := node.outputCapabilities()
	if images || files || node.IsDisabled() {
		return nil
	}
	return nodeutils.FieldError("operation", "请选择有效的文件操作")
}

func (node *Node) Run(ctx context.Context) base.NodeRunResult {
	node.selectionMu.Lock()
	node.selectedFiles, node.selectedImages, node.selectedText = nil, nil, nil
	node.selectionMu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan base.Event)
	close(events)
	done := make(chan base.FinalResult, 1)
	go func() {
		defer cancel()
		out := &base.Outputs{}
		if err := node.Validate(); err != nil {
			done <- nodeutils.FailFromError(node.Inputs, out, err)
			return
		}
		var files *attachments.FileAccess
		var text []string
		var images func(context.Context) ([]*pb.ImageInput, error)
		var err error
		readsFiles := node.ReadsFiles()
		if node.IsDisabled() {
			text = []string{}
			var value any = text
			out.Data = append(out.Data, base.Output{Name: "text", Type: constant.ParameterTypeArray, Value: &value})
		} else if node.Operation == OperationExtract {
			text = []string{}
			if node.HasTextOnlyOutput() {
				text, err = node.extractText(ctx)
			} else if readsFiles {
				text, err = readSelectedText(ctx, node.fileAccess())
				if err != nil {
					err = nodeutils.FieldError("include_files", err.Error())
				}
			}
			if err == nil && (readsFiles || node.HasTextOnlyOutput()) {
				var value any = text
				out.Data = append(out.Data, base.Output{Name: "text", Type: constant.ParameterTypeArray, Value: &value})
			}
		} else if readsFiles {
			files, text, err = node.read(ctx, out)
		}
		if err == nil && node.Operation == "attachments" && node.ReadsImages() && node.Images == nil && node.LoadImages != nil {
			err = errors.New("附件引用操作需要支持元数据的图片来源")
		}
		if err == nil && node.ReadsImages() && !node.HasTextOnlyOutput() {
			images, err = node.readImages(ctx, out)
		}
		if err == nil && node.Operation == "attachments" && node.ReadsFiles() {
			var refs any = []string{}
			out.Data = append(out.Data, base.Output{Name: "text", Type: constant.ParameterTypeArray, Value: &refs})
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			done <- nodeutils.FailFromError(node.Inputs, &base.Outputs{}, err)
			return
		}
		node.selectionMu.Lock()
		node.selectedFiles, node.selectedImages, node.selectedText = files, images, text
		node.selectionMu.Unlock()
		done <- base.FinalResult{Status: base.RunStatusSuccess, Inputs: node.Inputs, Outputs: out}
	}()
	return base.NodeRunResult{Events: events, Final: func() base.FinalResult { return <-done }, Cancel: cancel}
}

func (node *Node) ReadsImages() bool {
	images, _ := node.outputCapabilities()
	return images
}

func (node *Node) ReadsFiles() bool {
	_, files := node.outputCapabilities()
	return files
}

func (node *Node) ProvidesFileReferences() bool {
	return node.Operation != OperationExtract && node.ReadsFiles()
}

// HasTextOnlyOutput distinguishes new extract nodes from old snapshots whose
// text and image outputs had separate bindings.
func (node *Node) HasTextOnlyOutput() bool {
	return node.Operation == OperationExtract && node.TextOnlyOutput
}

// IsDisabled identifies an explicit no-op. Omitted options keep the defaults
// for their operation, and an unrecognized operation is a configuration error.
func (node *Node) IsDisabled() bool {
	_, _, known := node.defaultCapabilities()
	return known && node.IncludeImages != nil && !*node.IncludeImages && node.IncludeFiles != nil && !*node.IncludeFiles
}

func (node *Node) defaultCapabilities() (images, files, known bool) {
	switch node.Operation {
	case OperationExtract, "attachments":
		return true, true, true
	case "images":
		return true, false, true
	case "", "list", "read", "search", "parse":
		return false, true, true
	default:
		return false, false, false
	}
}

func (node *Node) outputCapabilities() (images, files bool) {
	images, files, known := node.defaultCapabilities()
	if !known {
		return false, false
	}
	if node.IncludeImages != nil {
		images = *node.IncludeImages
	}
	if node.IncludeFiles != nil {
		files = *node.IncludeFiles
	}
	return images, files
}

// SelectedFiles returns the runtime permission scoped to this node's last
// successful selection. The caller cannot mutate the node's copy.
func (node *Node) SelectedFiles() *attachments.FileAccess {
	node.selectionMu.RLock()
	defer node.selectionMu.RUnlock()
	if node.selectedFiles == nil {
		return nil
	}
	out := *node.selectedFiles
	return &out
}

func (node *Node) read(ctx context.Context, out *base.Outputs) (*attachments.FileAccess, []string, error) {
	listing := node.Operation == "" || node.Operation == "list" || node.Operation == "images" || node.Operation == "attachments"
	access := node.fileAccess()
	var files []attachments.FileInfo
	var err error
	if access != nil {
		files, err = access.List(ctx, "")
		if err != nil {
			return nil, nil, err
		}
	}
	if !listing && len(files) > 0 {
		files, err = node.selectFiles(files)
		if err != nil {
			return nil, nil, err
		}
	}
	fileOutput, selection := selectedFileOutput(access, files)
	results := make([]any, 0, len(files))
	var texts []string
	if !listing {
		// A search with no matches has already resolved to empty text.
		texts = make([]string, 0, len(files))
	}
	for _, f := range files {
		if listing {
			continue
		}
		result, err := access.Read(ctx, attachments.FileQuery{
			ID: f.ID, Operation: node.Operation,
			Query:  nodeutils.GetInputString(node.Inputs, "query"),
			Offset: nodeutils.GetInputInt(node.Inputs, "offset", 0),
			Limit:  nodeutils.GetInputInt(node.Inputs, "limit", 0),
		})
		if err != nil {
			return nil, nil, err
		}
		results = append(results, map[string]any{
			"file_id": f.ID, "name": f.Name, "ordinal": f.Ordinal,
			"text": result.Text, "status": result.Status, "offset": result.Offset, "next_offset": result.NextOffset, "truncated": result.Truncated,
		})
		if result.Text != "" {
			texts = append(texts, result.Text)
		}
	}
	var resultsValue, resultValue, textValue any = results, map[string]any{}, strings.Join(texts, "\n\n")
	if len(results) != 0 {
		resultValue = results[0]
	}
	out.Data = []base.Output{fileOutput}
	if node.Operation != "attachments" {
		out.Data = append(out.Data,
			base.Output{Name: "result", Type: constant.ParameterTypeObject, Value: &resultValue},
			base.Output{Name: "results", Type: constant.ParameterTypeArray, Value: &resultsValue},
			base.Output{Name: "text", Type: constant.ParameterTypeString, Value: &textValue})
	}
	return selection, texts, nil
}

func (node *Node) selectFiles(files []attachments.FileInfo) ([]attachments.FileInfo, error) {
	id := nodeutils.GetInputString(node.Inputs, "file_id")
	name := nodeutils.GetInputString(node.Inputs, "filename")
	ordinal := nodeutils.GetInputInt(node.Inputs, "ordinal", 0)
	all := nodeutils.GetInputBool(node.Inputs, "all", false)
	selectors := 0
	for _, set := range []bool{id != "", name != "", ordinal != 0, all} {
		if set {
			selectors++
		}
	}
	if selectors != 1 || ordinal < 0 || ordinal > attachments.MaxAttachments {
		return nil, nodeutils.FieldError("inputs.file_id", "请按文件 ID、文件名或本轮附件序号选择一个文件，或选择全部文件")
	}
	var matches []attachments.FileInfo
	for _, f := range files {
		if all || f.ID == id && id != "" || f.Name == name && name != "" || f.Ordinal == ordinal && ordinal > 0 {
			matches = append(matches, f)
		}
	}
	if !all && len(matches) > 1 {
		return nil, nodeutils.FieldError("inputs.filename", "文件名重复，请使用附件序号")
	}
	return matches, nil
}
