package file_read

import (
	"context"
	"slices"
	"time"

	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
)

func readSelectedText(ctx context.Context, files *attachments.FileAccess) ([]string, error) {
	if files == nil {
		return []string{}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return files.SelectedText(ctx)
}

func (node *Node) listFiles(ctx context.Context) ([]attachments.FileInfo, error) {
	if node.Files == nil {
		return nil, nil
	}
	return node.Files.List(ctx, "")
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
