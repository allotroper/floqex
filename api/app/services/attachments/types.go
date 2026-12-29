// Package attachments manages private chat inputs. All public identifiers are
// opaque and only meaningful within the authenticated entry point and actor.
package attachments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/services/harness/files"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
)

const (
	MaxAttachments  = file_policy.MaxChatFileCount
	MaxImages       = 4
	MaxBytes        = 5 << 20
	MaxTotalBytes   = 12 << 20
	MaxPixels       = 20_000_000
	MaxDocumentText = 64 << 10
)

// ImageLimits is advertised only by enabled, image-capable releases.
type ImageLimits struct {
	MaxImages     int      `json:"max_images"`
	MaxBytes      int64    `json:"max_bytes"`
	MaxTotalBytes int64    `json:"max_total_bytes"`
	MaxPixels     int64    `json:"max_pixels"`
	MimeTypes     []string `json:"mime_types"`
}

func Limits() *ImageLimits {
	return &ImageLimits{MaxImages: MaxImages, MaxBytes: MaxBytes, MaxTotalBytes: MaxTotalBytes, MaxPixels: MaxPixels, MimeTypes: []string{"image/jpeg", "image/png", "image/webp"}}
}

type Scope struct {
	WorkspaceID, AppID, Origin, ActorID string
}

type Run struct {
	Scope
	Kind, ID, ConversationID string
	VersionID, RoleID        string
}

type Input struct {
	Type     string `json:"type"`
	Field    string `json:"field,omitempty"`
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	importID string
}
type Inputs []Input

func (in Inputs) HasImages() bool {
	return slices.ContainsFunc(in, func(v Input) bool { return v.Type == "image" })
}

func (in Inputs) HasFiles() bool {
	return slices.ContainsFunc(in, func(v Input) bool { return v.Type == "file" || v.Type == "document" })
}

func (in Inputs) HasDocuments() bool {
	return slices.ContainsFunc(in, func(v Input) bool { return v.Type == "document" })
}

type View struct {
	Name      string `json:"name,omitempty"`
	TextBytes int    `json:"text_bytes,omitempty"`
	Type      string `json:"type"`
	FileID    string `json:"file_id"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	ExpiresAt int64  `json:"expires_at"`
	Expired   bool   `json:"expired"`
}

type HistoryImage struct {
	ID      string `json:"id"`
	Turn    int    `json:"turn"`
	Ordinal int    `json:"ordinal"`
	Expired bool   `json:"expired"`
	RunID   string `json:"-"`
}

var (
	errDocumentService = errors.New("文档解析服务暂时不可用，请稍后重试或改发 TXT 文件")
	ErrDocument        = errors.New("无法解析文档，请检查文件格式、内容是否完整，或改用包含正文的 UTF-8 文本文件")
	ErrInvalid         = errors.New("文件名、附件格式或来源无效，视觉输入仅支持静态 JPEG、PNG 或 WebP")
	ErrTooLarge        = errors.New("附件超过当前容量限制")
	ErrDenied          = errors.New("附件不存在或无权访问")
	ErrConflict        = errors.New("请求正在处理或已用于不同内容")
	ErrStorageFull     = errors.New("服务器附件存储空间不足，请联系管理员清理空间或扩容后重试")
	ErrUnavailable     = errors.New("暂时无法处理附件，请稍后重试")
	ErrExpired         = errors.New("附件已过期，请重新上传")
)

func Status(err error) int {
	switch {
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrExpired), errors.Is(err, ErrDocument), errors.Is(err, errDocumentOrigin):
		return http.StatusUnprocessableEntity
	case errors.Is(err, ErrTooLarge), errors.Is(err, errDocumentBudget):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, ErrDenied):
		return http.StatusNotFound
	case errors.Is(err, ErrConflict):
		return http.StatusConflict
	case errors.Is(err, ErrStorageFull):
		return http.StatusInsufficientStorage
	case errors.Is(err, ErrUnavailable), errors.Is(err, errDocumentService):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func invalidAt(i int, err error) error {
	if errors.Is(err, ErrDenied) {
		return ErrDenied
	}
	return fmt.Errorf("attachments[%d] %w", i, err)
}

func attachmentCountError(limit int) error {
	return invalidAt(limit, fmt.Errorf("%w，每条消息最多 %d 个附件", ErrTooLarge, limit))
}

func checkAttachmentCount(in Inputs, limit int) error {
	if len(in) > limit {
		return attachmentCountError(limit)
	}
	images := 0
	for i, attachment := range in {
		if attachment.Type == "image" {
			images++
			if images > MaxImages {
				return invalidAt(i, fmt.Errorf("%w，每条消息最多 %d 张图片", ErrTooLarge, MaxImages))
			}
		}
	}
	return nil
}

var validFileID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,96}$`)

func (in Input) valid() bool {
	if in.URL != "" {
		return in.Type == "image" && in.FileID == "" && validURL(in.URL)
	}
	return (in.Type == "image" || in.Type == "document" || in.Type == "file") && validFileID.MatchString(in.FileID)
}

// Parse the small array directly. A map would silently accept duplicate
// JSON keys and let two readers disagree on which file the request names.
func (in *Inputs) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return ErrInvalid
	}
	list := Inputs{}
	for dec.More() {
		i := len(list)
		if i >= MaxAttachments {
			return attachmentCountError(MaxAttachments)
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
			return invalidAt(i, ErrInvalid)
		}
		fields := map[string]string{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil || key != "type" && key != "file_id" && key != "url" && key != "field" {
				return invalidAt(i, ErrInvalid)
			}
			name := key.(string)
			if _, ok := fields[name]; ok {
				return invalidAt(i, ErrInvalid)
			}
			var value string
			if err := dec.Decode(&value); err != nil || value == "" {
				return invalidAt(i, ErrInvalid)
			}
			fields[name] = value
		}
		if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
			return invalidAt(i, ErrInvalid)
		}
		entry := Input{Type: fields["type"], Field: fields["field"], FileID: fields["file_id"], URL: fields["url"]}
		if !entry.valid() {
			return invalidAt(i, ErrInvalid)
		}
		list = append(list, entry)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim(']') {
		return ErrInvalid
	}
	if err := checkAttachmentCount(list, MaxAttachments); err != nil {
		return err
	}
	*in = list
	return nil
}

// Resources supplies an isolated private store and, optionally, network
// transport. The same URL policy and certificate checks apply to all transports.
type Resources struct {
	Objects files.ObjectStore
	Network mcpclient.Network
}
type resourcesKey struct{}

func WithResources(ctx context.Context, r Resources) context.Context {
	return context.WithValue(ctx, resourcesKey{}, r)
}

func resources(ctx context.Context) Resources {
	r, _ := ctx.Value(resourcesKey{}).(Resources)
	return r
}
