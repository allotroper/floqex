package dataset

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/upload_storage"
	"github.com/allotroper/floqex/api/library/config"
	"github.com/allotroper/floqex/api/library/convertor"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/constant"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/storage"
)

const (
	previewLimit    = 10
	previewMaxBytes = 256 << 10
)

var (
	errPreviewRead  = errors.New("无法读取文档，请确认文件完整后重新上传")
	errPreviewEmpty = errors.New("文档开头未提取到可预览的文字，可直接保存以处理全文")
)

type PreviewResult struct {
	Preview   []document.Document `json:"preview"`
	Total     int                 `json:"total"` // Number returned. Only an exact document count if not truncated.
	Truncated bool                `json:"truncated"`
}

type previewText struct {
	Text      string
	Truncated bool
}

// IndexingPreview checks authorization even on cache hits. Never use a preview
// key as an object path or as a source for the full indexing job.
func IndexingPreview(ctx context.Context, workspaceID, userID, sourceType, sourceID string, rule knowledge.ProcessRule, method string) (PreviewResult, error) {
	if err := normalizeProcessRule(&rule); err != nil {
		return PreviewResult{}, err
	}
	f, err := readyUpload(ctx, workspaceID, userID, sourceType, sourceID)
	if err != nil {
		return PreviewResult{}, err
	}
	source := uploadKey(f)
	key := previewKey(source, method, rule)
	return cachedPreview(ctx, key, func() (PreviewResult, error) {
		var entity *model.Entity
		if method == store.IndexingMethodExpensive {
			entity = model.NewDefaultEntity(constant.TextEmbedding)
		}
		return previewUpload(ctx, f, source, rule, entity)
	})
}

func previewUpload(ctx context.Context, f upload_storage.UploadStorage, source string, rule knowledge.ProcessRule, entity *model.Entity) (PreviewResult, error) {
	driver := config.GetString("deepcore.disk_driver")
	disk := storage.Disk(driver)
	if disk == nil {
		return PreviewResult{}, errPreviewRead
	}
	path, size := f.Path, f.FileSize
	switch f.Extension {
	case "txt", "md", "markdown", "csv":
		// Read the original text directly in ranges.
	case "pdf", "pptx", "xlsx", "docx":
		if f.Extension != "docx" {
			// A full conversion from a previous import takes precedence.
			if n := disk.Size(convertedPath(f)); n > 0 {
				path, size = convertedPath(f), n
				break
			}
		}
		sample, err := cachedPreview(ctx, source, func() (previewText, error) {
			return previewBinary(ctx, driver, f)
		})
		if err != nil {
			return PreviewResult{}, err
		}
		return previewRanges(ctx, strings.NewReader(sample.Text), int64(len(sample.Text)), path, sample.Truncated, rule, entity)
	default:
		// Single images and legacy DOC require the original; keep their
		// complete conversion so saving after a preview does not redo OCR.
		file, err := prepareFullUpload(ctx, f)
		if err != nil {
			return PreviewResult{}, err
		}
		path, size = file.Path, file.FileSize
	}
	r, err := storage.Open(ctx, driver, path)
	if err != nil {
		return PreviewResult{}, errPreviewRead
	}
	defer r.Close()
	return previewRanges(ctx, r, size, path, false, rule, entity)
}

func previewBinary(ctx context.Context, driver string, f upload_storage.UploadStorage) (previewText, error) {
	r, err := storage.Open(ctx, driver, f.Path)
	if err != nil {
		return previewText{}, errPreviewRead
	}
	defer r.Close()
	if f.Extension == "docx" {
		reader := &docxReader{src: r, size: f.FileSize}
		text, partial, err := convertor.PreviewDocx(ctx, reader, f.FileSize, previewMaxBytes)
		if err != nil {
			return previewText{}, errPreviewRead
		}
		if strings.TrimSpace(text) == "" {
			if partial {
				return previewText{}, errPreviewEmpty
			}
			return previewText{}, convertor.ErrNoText
		}
		return previewText{text, partial}, nil
	}
	data, err := convertor.PreviewPages(ctx, f.Extension, r, f.FileSize)
	if errors.Is(err, convertor.ErrNoText) {
		return previewText{}, errPreviewEmpty
	}
	if err != nil {
		return previewText{}, err
	}
	// A ranged Docling success does not certify that we reached the last page.
	return previewText{string(utf8Prefix(data, previewMaxBytes)), true}, nil
}

// Grow the sample only when one extra usable segment has not yet established
// the boundary of the last displayed segment. The byte cap also bounds scans
// of whitespace-only prefixes and sections removed by the cleaning rules.
func previewRanges(ctx context.Context, r io.ReaderAt, size int64, path string, partial bool, rule knowledge.ProcessRule, entity *model.Entity) (PreviewResult, error) {
	limit := int(min(size, previewMaxBytes))
	var data []byte
	for end := min(16<<10, limit); ; end = min(2*end, limit) {
		if err := ctx.Err(); err != nil {
			return PreviewResult{}, err
		}
		start := len(data)
		data = append(data, make([]byte, end-start)...)
		if n, err := r.ReadAt(data[start:], int64(start)); n != end-start || (err != nil && err != io.EOF) {
			return PreviewResult{}, errPreviewRead
		}
		text := data
		if int64(end) < size {
			text = utf8Prefix(data, end)
		}
		if !utf8.Valid(text) || bytes.IndexByte(text, 0) >= 0 {
			return PreviewResult{}, errPreviewRead
		}
		doc := document.Document{PageContent: string(bytes.TrimPrefix(text, []byte("\xef\xbb\xbf"))), MetaData: document.MetaData{Source: path}}
		docs, err := index_processor.Preview(doc, rule, entity, previewLimit+1)
		if err != nil {
			return PreviewResult{}, err
		}
		if len(docs) > previewLimit {
			return PreviewResult{docs[:previewLimit], previewLimit, true}, nil
		}
		if end == limit {
			truncated := partial || int64(end) < size
			if len(docs) == 0 {
				if truncated {
					return PreviewResult{}, errPreviewEmpty
				}
				return PreviewResult{}, convertor.ErrNoText
			}
			return PreviewResult{docs, len(docs), truncated}, nil
		}
	}
}

func utf8Prefix(data []byte, limit int) []byte {
	data = data[:min(len(data), limit)]
	start := len(data) - 1
	for start > 0 && !utf8.RuneStart(data[start]) {
		start--
	}
	if start >= 0 && !utf8.FullRune(data[start:]) {
		return data[:start]
	}
	return data
}
