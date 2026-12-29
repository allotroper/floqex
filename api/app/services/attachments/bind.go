package attachments

import (
	"context"
	"slices"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	root     = "@input"
	turn     = "turn"
	leaseTTL = 2 * time.Minute
)

// Read once per intake or catalog request. Do not apply the intake switch
// to previews, cleanup or the execution of previously accepted work.
func Enabled(db *gorm.DB, workspaceID string) bool {
	settings, err := filepolicy.System(private(db))
	return err == nil && settings.AllowsImages(workspaceID)
}

func (r Run) valid() bool {
	return r.ID != "" && len(r.ID) <= 36 && (r.Kind == "agent" || r.Kind == "async" || r.Kind == "workflow") && (r.ConversationID == "" || validID(r.ConversationID))
}

func (r Run) refs(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Ref{}).Where("origin=? AND run_kind=? AND run_id=?", r.Origin, r.Kind, r.ID).
		Where("attachment_id IN (?)", r.owned(db.Model(&model.File{})).Select("id"))
}

func (r Run) newRef(f model.File, task, source string, ordinal int, now time.Time) model.Ref {
	role := r.RoleID
	if role == "" {
		role = "root"
	}
	row := model.Ref{ID: snowflake.GetStringID(), AttachmentID: f.ID, Origin: r.Origin, RunKind: r.Kind, RunID: r.ID, TaskID: task, RoleID: role, VersionID: r.VersionID, Source: source, Ordinal: ordinal, Active: true}
	if r.Kind == "workflow" {
		until := now.Add(leaseTTL)
		row.LeaseUntil = &until
	}
	return row
}

// WorkflowAccess scopes both metadata queries and object reads to the
// positions assigned to one start parameter. An empty parameter has no access.
func WorkflowAccess(db *gorm.DB, run Run, images, files []int) (*ImageAccess, *FileAccess) {
	var imageAccess *ImageAccess
	var fileAccess *FileAccess
	if len(images) > 0 {
		imageAccess = &ImageAccess{db: db, run: run, ordinals: slices.Clone(images)}
	}
	if len(files) > 0 {
		fileAccess = &FileAccess{DB: db, Run: run, Current: true, ordinals: slices.Clone(files)}
	}
	return imageAccess, fileAccess
}

// Bind must use the transaction creating the request, conversation and run.
// Lock in ID order to avoid deadlocks between submissions with reversed inputs.
func Bind(tx *gorm.DB, r Run, in Inputs) error {
	if len(in) == 0 {
		return nil
	}
	if err := checkAttachmentCount(in, MaxAttachments); err != nil {
		return err
	}
	if !r.valid() {
		return ErrDenied
	}
	tx = private(tx)
	if err := r.check(tx); err != nil {
		return err
	}
	ids := make([]string, len(in))
	for i, v := range in {
		if !v.valid() || v.URL != "" || v.Type == "document" && (r.Origin != harness.OriginPlaza || r.Kind == "async") {
			return invalidAt(i, ErrInvalid)
		}
		ids[i] = v.FileID
	}
	var rows []model.File
	if err := r.owned(tx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("file_id IN ?", ids).Order("id").Find(&rows).Error; err != nil {
		return ErrUnavailable
	}
	byID := make(map[string]model.File, len(rows))
	for _, f := range rows {
		byID[f.FileID] = f
	}
	now := tx.NowFunc().UTC()
	var total, imageBytes, largest int64
	var textBytes int
	refs := make([]model.Ref, 0, len(ids))
	for i, id := range ids {
		f, ok := byID[id]
		if !ok || f.Kind != in[i].Type {
			return ErrDenied
		}
		if f.Kind == "document" {
			if f.TextBytes <= 0 {
				return invalidAt(i, ErrInvalid)
			}
			if f.TextBytes > MaxDocumentText-textBytes {
				return invalidAt(i, errDocumentBudget)
			}
			textBytes += f.TextBytes
		}
		if f.Status == model.Bound && (f.ConversationID == nil || *f.ConversationID != r.ConversationID) {
			return ErrDenied
		}
		if !available(f) || !f.ExpiresAt.After(now) {
			return invalidAt(i, ErrExpired)
		}
		total += f.SizeBytes
		if f.Kind == "image" {
			imageBytes += f.SizeBytes
		} else {
			largest = max(largest, f.SizeBytes)
		}
		if imageBytes > MaxTotalBytes {
			return invalidAt(i, ErrTooLarge)
		}
		refs = append(refs, r.newRef(f, root, turn, i+1, now))
	}
	// Serialize the final admission check with changes made by the administrator.
	settings, err := filepolicy.System(tx.Clauses(clause.Locking{Strength: "SHARE"}))
	if err != nil || !filepolicy.ValidRetention(settings.ChatImageRetentionDays) || settings.FileLimits == nil || !settings.FileLimits.ValidChat() {
		return ErrUnavailable
	}
	if !settings.AllowsImages(r.WorkspaceID) {
		return ErrDenied
	}
	limits := settings.FileLimits
	if len(in) > limits.MaxFiles {
		return attachmentCountError(limits.MaxFiles)
	}
	if total > limits.MaxTotalBytes || largest > limits.MaxBytes {
		return ErrTooLarge
	}
	updates := map[string]any{"status": model.Bound, "bound_at": now, "expires_at": now.AddDate(0, 0, settings.ChatImageRetentionDays)}
	if r.ConversationID != "" {
		updates["conversation_id"] = r.ConversationID
	}
	if err := r.owned(tx.Model(&model.File{})).Where("file_id IN ? AND status=?", ids, model.Pending).Updates(updates).Error; err != nil {
		return ErrUnavailable
	}
	if err := tx.Create(&refs).Error; err != nil {
		return ErrUnavailable
	}
	if id := in[0].importID; id != "" {
		res := tx.Model(&model.Import{}).Where("id=? AND status='ready'", id).Update("status", "accepted")
		if res.Error != nil {
			return ErrUnavailable
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
	}
	return nil
}

// LinkMessage links the actual user message, including synchronous workflow
// messages whose numeric run_id must remain NULL.
func LinkMessage(tx *gorm.DB, r Run, messageID string) error {
	if r.ID == "" {
		return nil
	}
	if !validID(messageID) || r.Origin != harness.OriginPlaza || !validID(r.ConversationID) {
		return ErrDenied
	}
	tx = private(tx)
	var count int64
	if err := tx.Table("plaza_chat_messages").Where("id=? AND app_id=? AND workspace_id=? AND conversation_id=? AND role='user'", messageID, r.AppID, r.WorkspaceID, r.ConversationID).Count(&count).Error; err != nil {
		return ErrUnavailable
	}
	if count != 1 {
		return ErrDenied
	}
	res := r.refs(tx).Where("task_id=? AND source=? AND message_id IS NULL", root, turn).Update("message_id", messageID)
	if res.Error != nil {
		return ErrUnavailable
	}
	if res.RowsAffected == 0 {
		return ErrDenied
	}
	return nil
}

type selected struct {
	model.File
	RefID       string
	Source      string
	Ordinal     int
	MessageID   *string
	TaskID      string
	RoleID      string
	ParentRefID *string
	VersionID   string
	Active      bool
	LeaseUntil  *time.Time
}

func (s Scope) inputs(db *gorm.DB) *gorm.DB {
	return s.owned(db.Table("chat_attachments")).
		Joins("JOIN chat_attachment_refs AS ref ON ref.attachment_id=chat_attachments.id AND ref.origin=chat_attachments.origin").
		Select("chat_attachments.*,ref.id AS ref_id,ref.source,ref.ordinal,ref.message_id,ref.task_id,ref.role_id,ref.parent_ref_id,ref.version_id,ref.active,ref.lease_until")
}

func (r Run) inputRows(db *gorm.DB) *gorm.DB {
	return r.inputs(db).Where("ref.run_id=? AND ref.run_kind=?", r.ID, r.Kind)
}

// Existing text-only fixtures and legacy SQLite snapshots lack these tables.
func legacy(db *gorm.DB) bool {
	return db.Dialector.Name() == "sqlite" && !db.Migrator().HasTable(&model.Ref{})
}

func ForRun(db *gorm.DB, r Run) ([]View, error) {
	if r.ID == "" || legacy(db) {
		return []View{}, nil
	}
	var rows []selected
	err := r.inputRows(private(db)).Where("ref.task_id=? AND ref.source=?", root, turn).Order("ref.ordinal").Scan(&rows).Error
	if err != nil {
		return nil, ErrUnavailable
	}
	result := make([]View, 0, len(rows))
	for _, row := range rows {
		result = append(result, view(row.File, db.NowFunc()))
	}
	return result, nil
}

func ForMessages(db *gorm.DB, s Scope, ids []string) (map[string][]View, error) {
	result := map[string][]View{}
	if len(ids) == 0 || legacy(db) {
		return result, nil
	}
	var rows []selected
	err := s.inputs(private(db)).Where("ref.message_id IN ? AND ref.task_id=? AND ref.source=?", ids, root, turn).Order("ref.message_id,ref.ordinal").Scan(&rows).Error
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, row := range rows {
		if row.MessageID != nil {
			result[*row.MessageID] = append(result[*row.MessageID], view(row.File, db.NowFunc()))
		}
	}
	return result, nil
}

func selection(db *gorm.DB, r Run, taskID string, current bool) ([]selected, error) {
	var rows []selected
	q := r.inputRows(db).Where("chat_attachments.kind=?", "image")
	if current {
		task := root
		if r.Kind == "agent" {
			if taskID == "" || taskID == root {
				return nil, ErrDenied
			}
			task = taskID
		}
		q = q.Where("(ref.source='turn' AND ref.task_id=?) OR (ref.source LIKE 'history:%' AND ref.task_id=?)", task, taskID)
	} else {
		q = q.Where("ref.source LIKE 'history:%' AND ref.task_id=?", taskID)
	}
	if err := q.Order("CASE WHEN ref.source='turn' THEN 0 ELSE 1 END,ref.id").Scan(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	return verifySelection(rows, r)
}

func verifySelection(rows []selected, r Run) ([]selected, error) {
	for _, row := range rows {
		if !row.Active || !available(row.File) || row.Status != model.Bound || row.ConversationID != nil && *row.ConversationID != r.ConversationID ||
			row.VersionID != "" && row.VersionID != r.VersionID || r.Kind == "agent" && row.RoleID != r.RoleID {
			return nil, ErrDenied
		}
	}
	return rows, nil
}

// Images performs the final authorization and integrity check before inference.
// An active reference acquired before expiry may finish the existing task.
func Images(ctx context.Context, db *gorm.DB, r Run, taskID string, includeCurrent bool) ([]*inference.ImageInput, error) {
	db = private(db.WithContext(ctx))
	if !r.valid() {
		return nil, ErrDenied
	}
	if err := r.check(db); err != nil {
		return nil, err
	}
	rows, err := selection(db, r, taskID, includeCurrent)
	if err != nil {
		return nil, err
	}
	var total int64
	for _, row := range rows {
		total += row.SizeBytes
	}
	if len(rows) > MaxImages || total > MaxTotalBytes {
		return nil, ErrTooLarge
	}
	if len(rows) == 0 {
		return nil, ErrDenied
	}
	images := make([]*inference.ImageInput, 0, len(rows))
	for _, row := range rows {
		// Do not let an expired file remain readable between task completion
		// and the cleanup worker's next pass.
		if err := checkExpiry(db, r, row); err != nil {
			return nil, err
		}
		body, err := read(ctx, row.File)
		if err != nil {
			return nil, err
		}
		images = append(images, &inference.ImageInput{MimeType: row.MimeType, Data: body, Source: row.Source, Ordinal: int32(row.Ordinal)})
	}
	return images, nil
}

// Grant projects the accepted turn to one scheduler-authorized role or bound
// workflow. Task identity is immutable, including across worker takeovers.
func Grant(tx *gorm.DB, r Run, taskID string) error {
	return grantKind(tx, r, taskID, "image")
}

func checkExpiry(db *gorm.DB, r Run, row selected) error {
	now := db.NowFunc()
	if row.ExpiresAt.After(now) {
		return nil
	}
	busy, err := occupied(db, row.File, model.Ref{RunKind: r.Kind, RunID: r.ID, LeaseUntil: row.LeaseUntil}, now)
	if err != nil {
		return ErrUnavailable
	}
	if !busy {
		return ErrExpired
	}
	return nil
}

func grantKind(tx *gorm.DB, r Run, taskID string, kinds ...string) error {
	if !r.valid() || r.Kind != "agent" || taskID == "" || taskID == root || r.RoleID == "" || r.VersionID == "" {
		return ErrDenied
	}
	tx = private(tx)
	if err := r.check(tx); err != nil {
		return err
	}
	var sources []selected
	if err := r.inputRows(tx).Where("chat_attachments.kind IN ? AND ref.source=? AND ref.task_id=?", kinds, turn, root).Order("ref.ordinal").Scan(&sources).Error; err != nil {
		return ErrUnavailable
	}
	maxCount := MaxAttachments
	if len(kinds) == 1 && kinds[0] == "image" {
		maxCount = MaxImages
	}
	if len(sources) == 0 || len(sources) > maxCount {
		return ErrDenied
	}
	grants := make([]model.Ref, 0, len(sources))
	for _, f := range sources {
		if !f.Active || f.Status != model.Bound || f.DeletedAt != nil || f.ConversationID != nil && *f.ConversationID != r.ConversationID {
			return ErrDenied
		}
		ref := r.newRef(f.File, taskID, turn, f.Ordinal, tx.NowFunc())
		ref.ParentRefID = &f.RefID
		grants = append(grants, ref)
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&grants).Error; err != nil {
		return ErrUnavailable
	}
	var existing []selected
	if err := r.inputRows(tx).Where("chat_attachments.kind IN ? AND ref.source=? AND ref.task_id=?", kinds, turn, taskID).Order("ref.ordinal").Scan(&existing).Error; err != nil {
		return ErrUnavailable
	}
	if len(existing) != len(sources) {
		return ErrDenied
	}
	for i, row := range existing {
		if !row.Active || row.RoleID != r.RoleID || row.VersionID != r.VersionID || row.ParentRefID == nil || *row.ParentRefID != sources[i].RefID {
			return ErrDenied
		}
	}
	return nil
}
