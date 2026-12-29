package file_read

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

func (node *Node) extractText(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	remaining := attachments.MaxDocumentText
	var items []attachments.AttachmentText
	if node.ReadsFiles() {
		access := node.fileAccess()
		if access != nil {
			files, err := access.SelectedTextWithOrdinals(ctx)
			if err != nil {
				return nil, nodeutils.FieldError("include_files", err.Error())
			}
			for _, file := range files {
				remaining -= len(file.Text)
			}
			items = files
		}
	}
	if node.ReadsImages() && node.Images != nil {
		images, err := node.Images.SelectedText(ctx, remaining)
		if err != nil {
			return nil, nodeutils.FieldError("include_images", err.Error())
		}
		items = append(items, images...)
	}
	if node.ReadsImages() && node.Images == nil && node.LoadImages != nil {
		return nil, nodeutils.FieldError("include_images", "图片解析需要授权的附件来源")
	}
	slices.SortFunc(items, func(a, b attachments.AttachmentText) int { return cmp.Compare(a.Ordinal, b.Ordinal) })
	text := make([]string, 0, len(items))
	for _, item := range items {
		text = append(text, item.Text)
	}
	return text, ctx.Err()
}

func readSelectedText(ctx context.Context, files *attachments.FileAccess) ([]string, error) {
	if files == nil {
		return []string{}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return files.SelectedText(ctx)
}

func (node *Node) fileAccess() *attachments.FileAccess {
	if node.LoadFiles != nil {
		return node.LoadFiles()
	}
	return node.Files
}

func selectedFileOutput(access *attachments.FileAccess, files []attachments.FileInfo) (base.Output, *attachments.FileAccess) {
	items := make([]any, 0, len(files))
	selected := make([]string, 0, len(files))
	for _, f := range files {
		selected = append(selected, f.ID)
		items = append(items, map[string]any{"file_id": f.ID, "name": f.Name, "size_bytes": f.SizeBytes, "ordinal": f.Ordinal, "turn": f.Turn, "expired": f.Expired})
	}
	var value any = items
	return base.Output{Name: "files", Type: constant.ParameterTypeArray, Value: &value}, access.Restrict(selected)
}

// Explicit operations reuse their selected windows. Reference-only operations
// load complete text on first use by a downstream user prompt.
func (node *Node) SelectedText(ctx context.Context) ([]string, error) {
	node.selectionMu.Lock()
	defer node.selectionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if node.selectedText == nil {
		text, err := readSelectedText(ctx, node.selectedFiles)
		if err != nil {
			return nil, err
		}
		node.selectedText = text
	}
	return slices.Clone(node.selectedText), nil
}
