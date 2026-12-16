package convertor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/config"
)

const maxConversionBytes = 16 << 20

var (
	errConversion  = errors.New("文档转换失败，请检查文件是否损坏、加密或超过解析限制")
	errUnavailable = errors.New("Docling 文档解析服务不可用，请检查服务配置或稍后重试")
	errTimeout     = errors.New("文档解析超时，请拆分文件后重试")
	ErrNoText      = errors.New("没有提取到可检索的文字，请检查文档内容或扫描清晰度")
)

// ConvertForIndex accepts only validated upload extensions. Never pass storage
// URLs, credentials or user-controlled filenames to the parser.
func ConvertForIndex(ctx context.Context, ext string, data []byte) ([]byte, error) {
	var content string
	var err error
	switch ext {
	case "doc":
		content, err = legacyWord(ctx, data)
	case "pdf", "xlsx", "pptx":
		content, err = docling(ctx, ext, ext, data)
	case "png", "jpg", "jpeg", "bmp", "tif", "tiff", "webp":
		content, err = docling(ctx, ext, "image", data)
	default:
		return nil, errConversion
	}
	if err != nil {
		return nil, err
	}
	content = strings.TrimSpace(strings.ReplaceAll(content, "<!-- image -->", ""))
	if content == "" {
		return nil, ErrNoText
	}
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) || len(content) > maxConversionBytes {
		return nil, errConversion
	}
	return []byte(content), nil
}

func docling(ctx context.Context, ext, format string, data []byte) (string, error) {
	base := strings.TrimRight(config.GetString("deepcore.docling_url"), "/")
	if base == "" {
		return "", errUnavailable
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"from_formats": format, "to_formats": "md", "image_export_mode": "placeholder",
		"do_ocr": "true", "ocr_preset": "rapidocr", "do_table_structure": "true",
		"md_compact_tables": "true", "document_timeout": "115",
	} {
		if err := form.WriteField(key, value); err != nil {
			return "", errConversion
		}
	}
	part, err := form.CreateFormFile("files", "document."+ext)
	if err != nil {
		return "", errConversion
	}
	if _, err := part.Write(data); err != nil || form.Close() != nil {
		return "", errConversion
	}
	ctx, cancel := context.WithTimeout(ctx, 125*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/convert/file", &body)
	if err != nil {
		return "", errUnavailable
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errTimeout
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errUnavailable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusGatewayTimeout || resp.StatusCode == http.StatusRequestTimeout:
		return "", errTimeout
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		return "", errUnavailable
	case resp.StatusCode != http.StatusOK:
		return "", errConversion
	}
	var result struct {
		Status   string            `json:"status"`
		Errors   []json.RawMessage `json:"errors"`
		Document struct {
			Markdown string `json:"md_content"`
		} `json:"document"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxConversionBytes+1))
	if err != nil || len(raw) > maxConversionBytes || !utf8.Valid(raw) || json.Unmarshal(raw, &result) != nil ||
		result.Status != "success" || len(result.Errors) != 0 {
		return "", errConversion
	}
	return result.Document.Markdown, nil
}

// Binary Word documents cannot be read as DOCX archives.
func legacyWord(ctx context.Context, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "antiword", "-m", "UTF-8.txt", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", errConversion
	}
	if err := cmd.Start(); err != nil {
		return "", errors.New("无法启动旧版 Word 解析器，请安装 antiword 或另存为 DOCX")
	}
	text, err := io.ReadAll(io.LimitReader(out, maxConversionBytes+1))
	if err != nil || len(text) > maxConversionBytes {
		cancel()
	}
	if waitErr := cmd.Wait(); waitErr != nil || err != nil || len(text) > maxConversionBytes {
		return "", errConversion
	}
	return string(text), nil
}
