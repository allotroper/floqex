package convertor

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// PreviewDocx reads the text prefix in ConvertDocx order. It does not extract
// embedded files, write attachments or validate the unread tail for indexing.
func PreviewDocx(ctx context.Context, r io.ReaderAt, size int64, limit int) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if r == nil || size <= 0 || limit <= 0 || limit > maxBytes {
		return "", false, errors.New("invalid DOCX preview input")
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", false, err
	}
	files := mapZipFiles(zr.File)
	types, err := getContentTypeDefinition(files["[Content_Types].xml"])
	if err != nil {
		return "", false, err
	}
	parts := make(map[string][]*zip.File)
	for _, part := range types.Overrides {
		f := files[part.PartName]
		if f == nil {
			return "", false, errors.New("invalid DOCX part reference")
		}
		parts[part.ContentType] = append(parts[part.ContentType], f)
	}
	if len(parts[docxBody]) == 0 {
		return "", false, errors.New("missing DOCX body")
	}

	var out strings.Builder
	for _, kind := range []string{docxHeader, docxBody, docxFooter} {
		if kind != docxHeader {
			out.WriteByte('\n')
		}
		for _, f := range parts[kind] {
			if out.Len() > limit {
				break
			}
			if err := ctx.Err(); err != nil {
				return "", false, err
			}
			text, err := previewDocxPart(ctx, f, limit+1-out.Len())
			if err != nil {
				return "", false, err
			}
			out.WriteString(text)
			out.WriteByte('\n')
		}
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	text := out.String()
	if len(text) <= limit {
		return text, false, nil
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit], true, nil
}

type docxPartReader struct {
	ctx context.Context
	r   io.Reader
}

func (r docxPartReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func previewDocxPart(ctx context.Context, f *zip.File, limit int) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	var r io.Reader = docxPartReader{ctx, rc}
	// xml.Decoder buffers an entire text node. Try a bounded prefix first so
	// a single huge paragraph cannot force a full read. For markup-heavy XML,
	// replay these bytes and continue on the same decompression stream.
	n := limit + (16 << 10)
	if f.UncompressedSize64 > uint64(n) {
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		end := n - 1
		for end > 0 && !utf8.RuneStart(buf[end]) {
			end--
		}
		text, err := xmlToText(bytes.NewReader(buf[:end]), docxBreaks, docxSkip, true, false, limit)
		if err == nil && len(text) == limit {
			return text, nil
		}
		r = io.MultiReader(bytes.NewReader(buf), r)
	}
	return xmlToText(r, docxBreaks, docxSkip, true, false, limit)
}
