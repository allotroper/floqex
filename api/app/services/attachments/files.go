package attachments

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FileLimits = filepolicy.FileLimits

func LimitsForFiles(db *gorm.DB) *FileLimits {
	s, err := filepolicy.System(private(db))
	if err != nil || s.FileLimits == nil || !s.FileLimits.ValidChat() {
		return nil
	}
	return s.FileLimits
}

var fileKinds = []string{"file", "document"}

func GrantFiles(tx *gorm.DB, r Run, taskID string) error {
	return grantKind(tx, r, taskID, fileKinds...)
}

// FileAccess is created from an authenticated run, never a model or client argument.
// Handles have no authority outside this task. Neither object keys nor public upload
// IDs appear in the model's attachments.
type FileAccess struct {
	DB               *gorm.DB
	Run              Run
	TaskID           string
	Current, History bool
	// nil is the unrestricted view of the authorized task. Once set, the
	// allowlist is immutable and may be shared by concurrent readers.
	allowed  map[string]struct{}
	ordinals []int
}

// Restrict creates an independent view over opaque handles already visible to
// this access. Additional restrictions can only narrow an existing allowlist.
func (a *FileAccess) Restrict(ids []string) *FileAccess {
	if a == nil {
		return nil
	}
	selected := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id != "" && a.allows(id) {
			selected[id] = struct{}{}
		}
	}
	if len(selected) == 0 {
		return nil
	}
	out := *a
	out.allowed = selected
	return &out
}

func (a *FileAccess) allows(id string) bool {
	if a.allowed == nil {
		return true
	}
	_, ok := a.allowed[id]
	return ok
}

type FileInfo struct {
	ID        string `json:"file_id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Ordinal   int    `json:"ordinal"`
	Turn      int    `json:"turn,omitempty"`
	Expired   bool   `json:"expired,omitempty"`
}

func (a *FileAccess) scope(ctx context.Context) (*gorm.DB, string, error) {
	if a == nil || a.DB == nil || !a.Run.valid() || (!a.Current && !a.History) {
		return nil, "", ErrDenied
	}
	task := root
	r := a.Run
	if r.Kind == "agent" {
		if a.TaskID == "" || a.TaskID == root || r.RoleID == "" || r.VersionID == "" {
			return nil, "", ErrDenied
		}
		task = a.TaskID
	} else if a.TaskID != "" || a.History {
		return nil, "", ErrDenied
	}
	db := private(a.DB.WithContext(ctx))
	if err := r.check(db); err != nil {
		return nil, "", err
	}
	return db, task, nil
}

func (a *FileAccess) currentRows(db *gorm.DB, task string) ([]selected, error) {
	if !a.Current {
		return nil, nil
	}
	var rows []selected
	q := a.Run.inputRows(db).Where("chat_attachments.kind IN ? AND ref.source=? AND ref.task_id=?", fileKinds, turn, task)
	if a.ordinals != nil {
		q = q.Where("ref.ordinal IN ?", a.ordinals)
	}
	if err := q.Order("ref.ordinal").Scan(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	if len(rows) == 0 || len(rows) > MaxAttachments {
		return nil, ErrDenied
	}
	return verifySelection(rows, a.Run)
}

func (a *FileAccess) id(row selected) string {
	return "f_" + checksum([]byte(a.Run.ID + "/" + row.RefID + "/" + row.FileID))[:24]
}

func (a *FileAccess) canRecall(db *gorm.DB) bool {
	return a.History && a.Run.Kind == "agent" && a.Run.Origin != harness.OriginDebug && a.Run.ConversationID != "" && !legacy(db) && Enabled(db, a.Run.WorkspaceID)
}

func (a *FileAccess) prior(db *gorm.DB, id string) (prior, error) {
	var row prior
	t, n, err := position(id)
	if err != nil || !a.canRecall(db) {
		return row, ErrDenied
	}
	res := priorTurns(db, a.Run, fileKinds).Where("prior.turn=? AND ref.ordinal=?", t, n).Limit(1).Scan(&row)
	if res.Error != nil {
		return row, ErrUnavailable
	}
	if res.RowsAffected != 1 || row.handle(a.Run) != id {
		return row, ErrDenied
	}
	return row, nil
}

// List performs metadata queries only. The last history handle can page older turns.
func (a *FileAccess) List(ctx context.Context, before string) ([]FileInfo, error) {
	db, task, err := a.scope(ctx)
	if err != nil {
		return nil, err
	}
	result := []FileInfo{}
	if before != "" && !a.History {
		return nil, ErrInvalid
	}
	if before != "" && !a.allows(before) {
		return nil, ErrDenied
	}
	if before == "" {
		rows, err := a.currentRows(db, task)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			id := a.id(row)
			if !a.allows(id) {
				continue
			}
			if err := checkExpiry(db, a.Run, row); err != nil {
				return nil, err
			}
			result = append(result, FileInfo{ID: id, Name: row.Name, SizeBytes: row.SizeBytes, Ordinal: row.Ordinal})
		}
	}
	if a.canRecall(db) {
		q := priorTurns(db, a.Run, fileKinds).Where("chat_attachments.status=? AND chat_attachments.deleted_at IS NULL AND chat_attachments.expires_at>?", model.Bound, db.NowFunc().UTC())
		if before != "" {
			p, err := a.prior(db, before)
			if err != nil {
				return nil, err
			}
			q = q.Where("prior.turn<? OR (prior.turn=? AND ref.ordinal>?)", p.Turn, p.Turn, p.Ordinal)
		}
		var rows []prior
		if err := q.Order("prior.turn DESC,ref.ordinal ASC").Limit(8).Scan(&rows).Error; err != nil {
			return nil, ErrUnavailable
		}
		for _, p := range rows {
			id := p.handle(a.Run)
			if !a.allows(id) || !available(p.File) || !p.ExpiresAt.After(db.NowFunc()) {
				continue
			}
			result = append(result, FileInfo{ID: id, Name: p.Name, SizeBytes: p.SizeBytes, Turn: p.Turn, Ordinal: p.Ordinal})
		}
	}
	return result, nil
}

func (a *FileAccess) resolve(ctx context.Context, id string) (model.File, error) {
	db, task, err := a.scope(ctx)
	if err != nil {
		return model.File{}, err
	}
	if !a.allows(id) {
		return model.File{}, ErrDenied
	}
	r := a.Run
	if strings.HasPrefix(id, "f_") {
		rows, err := a.currentRows(db, task)
		if err != nil {
			return model.File{}, err
		}
		for _, row := range rows {
			if a.id(row) == id {
				return row.File, checkExpiry(db, r, row)
			}
		}
		return model.File{}, ErrDenied
	}
	if !a.History || r.Origin == harness.OriginDebug {
		return model.File{}, ErrDenied
	}
	// A previously selected file is pinned for this task even across approval waits.
	t, n, err := position(id)
	if err != nil {
		return model.File{}, ErrDenied
	}
	source := "history:" + strconv.Itoa(t)
	var picked selected
	err = db.Transaction(func(tx *gorm.DB) error {
		q := func() error {
			rows := []selected{}
			if e := r.inputRows(tx).Where("ref.source=? AND ref.task_id=? AND ref.ordinal=? AND chat_attachments.kind IN ?", source, task, n, fileKinds).Scan(&rows).Error; e != nil {
				return ErrUnavailable
			}
			if len(rows) == 0 {
				return gorm.ErrRecordNotFound
			}
			if _, e := verifySelection(rows, r); e != nil {
				return e
			}
			picked = rows[0]
			if picked.ParentRefID == nil {
				return ErrDenied
			}
			p := prior{File: picked.File, RefID: *picked.ParentRefID, Turn: t, Ordinal: n}
			if p.handle(r) != id {
				return ErrDenied
			}
			return checkExpiry(tx, r, picked)
		}
		if e := q(); !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		p, e := a.prior(tx, id)
		if e != nil {
			return e
		}
		var f model.File
		if e = r.owned(tx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND conversation_id=?", p.ID, r.ConversationID).Take(&f).Error; e != nil {
			return ErrDenied
		}
		if !available(f) || f.Status != model.Bound || !f.ExpiresAt.After(tx.NowFunc()) {
			return ErrExpired
		}
		ref := r.newRef(f, task, source, n, tx.NowFunc().UTC())
		ref.ParentRefID = &p.RefID
		if tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ref).Error != nil {
			return ErrUnavailable
		}
		return q()
	})
	return picked.File, err
}

const FileWindow = 16 << 10

type FileQuery struct {
	ID        string `json:"file_id"`
	Operation string `json:"-"`
	Query     string `json:"query,omitempty"`
	Offset    int    `json:"offset,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}
type FileResult struct {
	Status     string `json:"status"`
	Text       string `json:"text,omitempty"`
	Offset     int    `json:"offset"`
	NextOffset int    `json:"next_offset"`
	Truncated  bool   `json:"truncated"`
}

func (q FileQuery) Valid() bool {
	return q.ID != "" && len(q.ID) <= 128 && q.Offset >= 0 && q.Limit >= 0 && q.Limit <= FileWindow && len(q.Query) <= 512 &&
		(q.Operation == "read" && q.Query == "" || q.Operation == "search" && strings.TrimSpace(q.Query) != "" || q.Operation == "parse")
}

// OpenOriginal is the only source for readers, including future format-specific tools.
func (a *FileAccess) OpenOriginal(ctx context.Context, id string) ([]byte, string, error) {
	f, err := a.resolve(ctx, id)
	if err != nil {
		return nil, "", err
	}
	body, err := read(ctx, f)
	return body, f.Name, err
}

func (a *FileAccess) Read(ctx context.Context, q FileQuery) (FileResult, error) {
	if !q.Valid() {
		return FileResult{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	f, err := a.resolve(ctx, q.ID)
	if err != nil {
		return FileResult{}, err
	}
	return readWindow(ctx, f, q)
}
