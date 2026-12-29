package attachments

import (
	"context"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"gorm.io/gorm"
)

// ImageAccess limits a workflow to the current images granted to its run or
// bound Agent task. History is intentionally excluded.
type ImageAccess struct {
	db       *gorm.DB
	run      Run
	taskID   string
	ordinals []int
}

func NewImageAccess(db *gorm.DB, run Run, taskID string) *ImageAccess {
	return &ImageAccess{db: db, run: run, taskID: taskID}
}

// ImageInfo is safe model-independent metadata. The private reference stamps
// a successful selection to the exact authorized row, even if a caller later
// tries to replace the corresponding ordinal.
type ImageInfo struct {
	Ordinal     int32  `json:"ordinal"`
	MimeType    string `json:"mime_type"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	referenceID string
}

func (a *ImageAccess) rows(ctx context.Context, ordinals []int32, metadataOnly bool) ([]selected, error) {
	if a == nil || a.db == nil || !a.run.valid() {
		return nil, ErrDenied
	}
	r := a.run
	task := root
	if r.Kind == "agent" {
		if a.taskID == "" || a.taskID == root || r.RoleID == "" || r.VersionID == "" {
			return nil, ErrDenied
		}
		task = a.taskID
	} else if a.taskID != "" {
		return nil, ErrDenied
	}
	db := private(a.db.WithContext(ctx))
	if err := r.check(db); err != nil {
		return nil, err
	}
	q := r.inputRows(db).Where("chat_attachments.kind=? AND ref.source=? AND ref.task_id=?", "image", turn, task)
	if a.ordinals != nil {
		q = q.Where("ref.ordinal IN ?", a.ordinals)
	}
	if metadataOnly {
		q = q.Select(`chat_attachments.workspace_id, chat_attachments.app_id, chat_attachments.origin,
			chat_attachments.actor_kind, chat_attachments.actor_id, chat_attachments.conversation_id,
			chat_attachments.kind, chat_attachments.mime_type, chat_attachments.size_bytes,
			chat_attachments.width, chat_attachments.height, chat_attachments.status,
			chat_attachments.expires_at, chat_attachments.deleted_at,
			ref.id AS ref_id, ref.source, ref.ordinal, ref.role_id, ref.version_id, ref.active, ref.lease_until`)
	}
	if len(ordinals) > 0 {
		q = q.Where("ref.ordinal IN ?", ordinals)
	}
	var rows []selected
	if err := q.Order("ref.ordinal").Scan(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	if _, err := verifySelection(rows, r); err != nil {
		return nil, err
	}
	var total int64
	for _, row := range rows {
		total += row.SizeBytes
		if err := checkExpiry(db, r, row); err != nil {
			return nil, err
		}
	}
	if len(rows) > MaxImages || total > MaxTotalBytes {
		return nil, ErrTooLarge
	}
	return rows, nil
}

// List returns only metadata and does not open any image objects. Ordinal
// zero lists the current turn, otherwise use the original attachment position.
func (a *ImageAccess) List(ctx context.Context, ordinal int32) ([]ImageInfo, error) {
	var filter []int32
	if ordinal < 0 || ordinal > MaxAttachments {
		return nil, ErrInvalid
	}
	if ordinal != 0 {
		filter = []int32{ordinal}
	}
	rows, err := a.rows(ctx, filter, true)
	if err != nil {
		return nil, err
	}
	images := make([]ImageInfo, 0, len(rows))
	for _, row := range rows {
		images = append(images, ImageInfo{Ordinal: int32(row.Ordinal), MimeType: row.MimeType, Width: row.Width, Height: row.Height, referenceID: row.RefID})
	}
	return images, nil
}

// Load rechecks the selected references and opens exactly their objects. An
// empty selection never falls back to all available images.
func (a *ImageAccess) Load(ctx context.Context, selected []ImageInfo) ([]*pb.ImageInput, error) {
	if len(selected) == 0 {
		return nil, nil
	}
	if len(selected) > MaxImages {
		return nil, ErrTooLarge
	}
	ordinals := make([]int32, 0, len(selected))
	refs := make(map[int32]string, len(selected))
	for _, image := range selected {
		if image.Ordinal < 1 || image.Ordinal > MaxAttachments || image.referenceID == "" || refs[image.Ordinal] != "" {
			return nil, ErrDenied
		}
		refs[image.Ordinal] = image.referenceID
		ordinals = append(ordinals, image.Ordinal)
	}
	rows, err := a.rows(ctx, ordinals, false)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(selected) {
		return nil, ErrDenied
	}
	for _, row := range rows {
		if refs[int32(row.Ordinal)] != row.RefID {
			return nil, ErrDenied
		}
	}
	return readImages(ctx, rows)
}

// LoadAll preserves older vision nodes that explicitly receive the turn's
// entire image set. Typed outputs always use Load with an explicit selection.
func (a *ImageAccess) LoadAll(ctx context.Context) ([]*pb.ImageInput, error) {
	rows, err := a.rows(ctx, nil, false)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrDenied
	}
	return readImages(ctx, rows)
}

func readImages(ctx context.Context, rows []selected) ([]*pb.ImageInput, error) {
	images := make([]*pb.ImageInput, 0, len(rows))
	for _, row := range rows {
		body, err := read(ctx, row.File)
		if err != nil {
			return nil, err
		}
		images = append(images, &pb.ImageInput{MimeType: row.MimeType, Data: body, Source: row.Source, Ordinal: int32(row.Ordinal)})
	}
	return images, nil
}
