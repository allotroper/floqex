package attachments

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/services/attach"
	"github.com/allotroper/floqex/api/library/convertor"
)

const (
	documentMagic      = "FLQDOC\x01"
	documentHeaderSize = len(documentMagic) + 8
	documentMIME       = "application/octet-stream"
)

var documentSlots = make(chan struct{}, 2)

func documentExtension(name string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.TrimSpace(name))), ".")
	switch ext {
	case "txt", "md", "markdown", "csv", "docx", "pdf", "xlsx", "pptx", "doc", "xls":
		return ext
	}
	return ""
}

func validFileName(name string) bool {
	if len(name) > 255 || !utf8.ValidString(name) || strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\:") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return name != "" && name != "." && name != ".."
}

func extractDocument(ctx context.Context, ext string, body []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case documentSlots <- struct{}{}:
		defer func() { <-documentSlots }()
	case <-ctx.Done():
		return "", ErrUnavailable
	}
	if ext == "docx" || ext == "xlsx" || ext == "pptx" {
		if err := checkArchive(ctx, body); err != nil {
			return "", err
		}
	}
	if attach.ValidateDatasetFile(ext, body) != nil {
		return "", ErrDocument
	}
	var text string
	var err error
	switch ext {
	case "docx":
		var partial bool
		text, partial, err = convertor.PreviewDocx(ctx, bytes.NewReader(body), int64(len(body)), maxParsedText)
		if partial {
			return "", errDocumentBudget
		}
		text = strings.TrimSpace(text)
	case "pdf", "xlsx", "pptx":
		// This only calls the configured Docling converter with an anonymous
		// filename. Its response excludes partial conversions and redirects.
		var parsed []byte
		parsed, err = convertor.ConvertForIndex(ctx, ext, body)
		text = string(parsed)
	default:
		return "", ErrDocument
	}
	if ctx.Err() != nil {
		return "", ErrUnavailable
	}
	if convertor.IsServiceFailure(err) {
		return "", errDocumentService
	}
	if err != nil || !validDocumentText(text) {
		return "", ErrDocument
	}
	if len(text) > maxParsedText {
		return "", errDocumentBudget
	}
	return text, nil
}

func validDocumentText(text string) bool {
	return strings.TrimSpace(text) != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// Verify actual expanded lengths and CRCs before handing the archive to
// either parser. Never extract a user-controlled path onto the filesystem.
func checkArchive(ctx context.Context, data []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 2048 {
		return ErrDocument
	}
	remaining, compressed := uint64(16<<20), uint64(len(data))
	for _, f := range z.File {
		if ctx.Err() != nil {
			return ErrUnavailable
		}
		if f.UncompressedSize64 > remaining || f.CompressedSize64 > compressed || f.Flags&1 != 0 ||
			(f.Name == "[Content_Types].xml" && f.UncompressedSize64 > 2<<20) || !fs.ValidPath(strings.TrimSuffix(f.Name, "/")) ||
			strings.ContainsAny(f.Name, "\\:") || f.Mode()&fs.ModeSymlink != 0 {
			return ErrDocument
		}
		remaining -= f.UncompressedSize64
		compressed -= f.CompressedSize64
		rc, err := f.Open()
		if err != nil {
			return ErrDocument
		}
		n, err := io.Copy(io.Discard, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
		rc.Close()
		if err != nil || n != int64(f.UncompressedSize64) {
			return ErrDocument
		}
	}
	return nil
}

func unpackDocument(data []byte, f model.File) ([]byte, string, error) {
	if len(data) < documentHeaderSize || string(data[:len(documentMagic)]) != documentMagic {
		return nil, "", ErrUnavailable
	}
	header := data[len(documentMagic):documentHeaderSize]
	payload := data[documentHeaderSize:]
	if int64(binary.BigEndian.Uint32(header)) != f.SizeBytes || int(binary.BigEndian.Uint32(header[4:])) != f.TextBytes ||
		int64(len(payload)) != f.SizeBytes+int64(f.TextBytes) {
		return nil, "", ErrUnavailable
	}
	text := string(payload[f.SizeBytes:])
	if !validDocumentText(text) {
		return nil, "", ErrUnavailable
	}
	return payload[:f.SizeBytes:f.SizeBytes], text, nil
}
