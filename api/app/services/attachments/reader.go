package attachments

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/library/convertor"
)

const (
	maxParsedText = 16 << 20
	derivedSuffix = ".parsed-v1"
)

// The immutable derivative is in the same private bucket and owned by the raw
// object's lifecycle. It is never used to authorize a read or as a file handle.
func parsedDocument(ctx context.Context, f model.File, ext string, body []byte) (string, error) {
	store, err := objects(ctx)
	if err != nil {
		return "", err
	}
	key := f.ObjectKey + derivedSuffix
	prefix := ext + "\n" + f.SHA256 + "\n"
	if rc, e := store.Open(ctx, key); e == nil {
		data, e := io.ReadAll(io.LimitReader(rc, maxParsedText+256))
		rc.Close()
		if e == nil && bytes.HasPrefix(data, []byte(prefix)) {
			digest, text, ok := bytes.Cut(data[len(prefix):], []byte("\n"))
			if ok && len(text) <= maxParsedText && string(digest) == checksum(text) && validDocumentText(string(text)) {
				return string(text), nil
			}
		}
	}
	text, err := extractDocument(ctx, ext, body)
	if err != nil {
		return "", err
	}
	// A concurrent reader may have published an equivalent immutable copy.
	// Failure to populate this optional cache does not discard a valid conversion.
	_ = store.Put(ctx, key, []byte(prefix+checksum([]byte(text))+"\n"+text))
	return text, ctx.Err()
}

func readWindow(ctx context.Context, f model.File, q FileQuery) (FileResult, error) {
	ext := documentExtension(f.Name)
	binaryDoc := ext == "docx" || ext == "xlsx" || ext == "pptx" || ext == "pdf"
	if q.Operation != "parse" && binaryDoc {
		return FileResult{Status: "use_parse_document"}, nil
	}
	if q.Operation == "parse" && !binaryDoc {
		return FileResult{Status: "unsupported_format"}, nil
	}
	if q.Operation != "parse" && f.Kind == "file" && f.TextBytes == 0 {
		var result FileResult
		var queryErr error
		err := verifyObject(ctx, f, func(r io.Reader, size int64) error {
			result, queryErr = scanText(r, int(size), q)
			if queryErr != nil && queryErr != ErrInvalid {
				return queryErr
			}
			return nil
		})
		if err != nil {
			return FileResult{}, err
		}
		return result, queryErr
	}
	body, err := read(ctx, f)
	if err != nil {
		return FileResult{}, err
	}
	if q.Operation == "parse" {
		text, err := parsedDocument(ctx, f, ext, body)
		if err != nil {
			return FileResult{}, err
		}
		body = []byte(text)
	} else {
		body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
			return FileResult{Status: "unsupported_format"}, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return FileResult{}, err
	}
	return window(body, q)
}

// Search in overlapping blocks. A match in the second half is deferred so
// there is always room for its full window, even across a block boundary.
// Validate the rest of the original too: a UTF-8 prefix alone is not text.
func scanText(r io.Reader, size int, q FileQuery) (FileResult, error) {
	in := bufio.NewReaderSize(r, min(size, 4*FileWindow))
	if head, _ := in.Peek(3); bytes.Equal(head, []byte("\xef\xbb\xbf")) {
		_, _ = in.Discard(3)
		size -= 3
	}
	var result FileResult
	for base := 0; ; {
		block, err := in.Peek(min(in.Size(), size-base))
		if err != nil {
			return FileResult{}, err
		}
		last := base+len(block) == size
		if !last {
			// Leave the last (possibly partial) rune to the next block.
			end := len(block) - 1
			for end > 0 && !utf8.RuneStart(block[end]) {
				end--
			}
			if len(block)-end > utf8.UTFMax {
				return FileResult{Status: "unsupported_format"}, nil
			}
			block = block[:end]
		}
		if !utf8.Valid(block) || bytes.IndexByte(block, 0) >= 0 {
			return FileResult{Status: "unsupported_format"}, nil
		}
		step := len(block) / 2
		for step > 0 && !utf8.RuneStart(block[step]) {
			step--
		}
		if result.Status == "" && (last || q.Offset < base+step) {
			local := q
			local.Offset = max(0, q.Offset-base)
			candidate, err := window(block, local)
			if err != nil {
				return FileResult{}, err
			}
			if last || candidate.Status == "ok" && candidate.Offset < step {
				result = candidate
				result.Offset += base
				result.NextOffset += base
				result.Truncated = result.NextOffset < size
			}
		}
		if last {
			if result.Status == "no_match" {
				result.Offset = q.Offset
			}
			return result, nil
		}
		_, _ = in.Discard(step)
		base += step
	}
}

// Cursors count UTF-8 bytes. A hit includes surrounding context and an absolute
// offset so another tool can continue without reading the omitted prefix.
func window(body []byte, q FileQuery) (FileResult, error) {
	start := q.Offset
	if start > len(body) || start < len(body) && !utf8.RuneStart(body[start]) {
		return FileResult{}, ErrInvalid
	}
	limit := q.Limit
	if limit == 0 {
		limit = FileWindow
	}
	if q.Query != "" {
		if strings.TrimSpace(q.Query) == "" || len(q.Query) > limit {
			return FileResult{}, ErrInvalid
		}
		hit := bytes.Index(body[start:], []byte(q.Query))
		if hit < 0 {
			return FileResult{Status: "no_match", Offset: start, NextOffset: len(body)}, nil
		}
		start += hit - min(hit, min(256, (limit-len(q.Query))/2))
		for start < len(body) && !utf8.RuneStart(body[start]) {
			start++
		}
	}
	end := min(start+limit, len(body))
	for end > start && end < len(body) && !utf8.RuneStart(body[end]) {
		end--
	}
	if end == start && start < len(body) {
		return FileResult{}, ErrInvalid
	}
	return FileResult{Status: "ok", Text: string(body[start:end]), Offset: start, NextOffset: end, Truncated: end < len(body)}, nil
}

type AttachmentText struct {
	Ordinal int
	Text    string
}

// SelectedText returns complete text in attachment order within a shared budget.
func (a *FileAccess) SelectedText(ctx context.Context) ([]string, error) {
	items, err := a.SelectedTextWithOrdinals(ctx)
	if err != nil {
		return nil, err
	}
	text := make([]string, 0, len(items))
	for _, item := range items {
		text = append(text, item.Text)
	}
	return text, nil
}

func (a *FileAccess) SelectedTextWithOrdinals(ctx context.Context) ([]AttachmentText, error) {
	files, err := a.List(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]AttachmentText, 0, len(files))
	remaining := MaxDocumentText
	for _, item := range files {
		f, err := a.resolve(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		ext := documentExtension(f.Name)
		binary := ext == "docx" || ext == "xlsx" || ext == "pptx" || ext == "pdf"
		if !binary && f.SizeBytes > int64(remaining+3) {
			return nil, errDocumentBudget
		}
		body, err := read(ctx, f)
		if err != nil {
			return nil, err
		}
		var text string
		if binary {
			text, err = parsedDocument(ctx, f, ext, body)
			if err != nil {
				return nil, err
			}
		} else {
			body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
			if !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
				return nil, ErrDocument
			}
			text = string(body)
		}
		if len(text) > remaining {
			return nil, errDocumentBudget
		}
		remaining -= len(text)
		out = append(out, AttachmentText{Ordinal: item.Ordinal, Text: text})
	}
	return out, ctx.Err()
}

// SelectedText reads only images authorized for this attachment parameter.
func (a *ImageAccess) SelectedText(ctx context.Context, remaining int) ([]AttachmentText, error) {
	selected, err := a.List(ctx, 0)
	if err != nil {
		return nil, err
	}
	images, err := a.Load(ctx, selected)
	if err != nil {
		return nil, err
	}
	out := make([]AttachmentText, 0, len(images))
	for _, image := range images {
		var ext string
		switch image.MimeType {
		case "image/png":
			ext = "png"
		case "image/jpeg":
			ext = "jpg"
		case "image/webp":
			ext = "webp"
		default:
			return nil, ErrDocument
		}
		text, err := extractImageText(ctx, ext, image.Data)
		if err != nil {
			return nil, err
		}
		if len(text) > remaining {
			return nil, errDocumentBudget
		}
		remaining -= len(text)
		out = append(out, AttachmentText{Ordinal: int(image.Ordinal), Text: text})
	}
	return out, ctx.Err()
}

func extractImageText(ctx context.Context, ext string, data []byte) (string, error) {
	select {
	case documentSlots <- struct{}{}:
		defer func() { <-documentSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	text, err := convertor.ConvertForIndex(ctx, ext, data)
	if errors.Is(err, convertor.ErrNoText) {
		return "", nil
	}
	return string(text), err
}
