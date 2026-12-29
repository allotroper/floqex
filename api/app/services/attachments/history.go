package attachments

import (
	"fmt"
	"strconv"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type prior struct {
	model.File
	RefID       string
	Ordinal     int
	Turn        int
	OriginalRun string
}

func (p prior) handle(r Run) string {
	// Position is a paging cursor, authenticated by the private file identifier.
	// A handle from a different run is never valid, even for the same actor.
	return fmt.Sprintf("%d.%d.%s", p.Turn, p.Ordinal, checksum([]byte(r.ID + "/" + p.RefID + "/" + p.FileID))[:32])
}

func position(id string) (int, int, error) {
	parts := strings.Split(id, ".")
	if len(parts) != 3 {
		return 0, 0, ErrInvalid
	}
	t, err := strconv.Atoi(parts[0])
	if err != nil || t < 1 {
		return 0, 0, ErrInvalid
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n < 1 || n > MaxAttachments {
		return 0, 0, ErrInvalid
	}
	return t, n, nil
}

func historyQuery(db *gorm.DB, r Run) *gorm.DB { return priorTurns(db, r, []string{"image"}) }

func priorTurns(db *gorm.DB, r Run, kinds []string) *gorm.DB {
	// Count successful turns, including text-only messages, before joining images.
	turns := db.Table("harness_runs AS hr").Joins("JOIN harness_sessions AS hs ON hs.run_id=hr.id").
		Where("hs.conversation_id=? AND hr.workspace_id=? AND hr.app_id=? AND hr.user_id=? AND hr.origin=? AND hr.status='succeeded' AND hr.id<>?", r.ConversationID, r.WorkspaceID, r.AppID, r.ActorID, r.Origin, r.ID).
		Select("CAST(hr.id AS TEXT) AS original_run,ROW_NUMBER() OVER (ORDER BY hr.id) AS turn")
	q := r.inputs(db).Where("chat_attachments.kind IN ?", kinds).Joins("JOIN (?) AS prior ON prior.original_run=ref.run_id", turns).
		Where("chat_attachments.conversation_id=? AND ref.run_kind='agent' AND ref.source=? AND ref.task_id=?", r.ConversationID, turn, root).
		Select("chat_attachments.*,ref.id AS ref_id,ref.ordinal,prior.turn,prior.original_run")
	if r.Origin == harness.OriginPlaza {
		q = q.Joins("JOIN plaza_chat_messages AS msg ON msg.id=ref.message_id AND msg.conversation_id=chat_attachments.conversation_id AND msg.app_id=chat_attachments.app_id AND msg.workspace_id=chat_attachments.workspace_id AND msg.role='user' AND CAST(msg.run_id AS TEXT)=ref.run_id")
	}
	return q
}

func findHistory(db *gorm.DB, r Run, id string) (prior, error) {
	t, n, err := position(id)
	if err != nil {
		return prior{}, err
	}
	var row prior
	result := historyQuery(db, r).Where("prior.turn=? AND ref.ordinal=?", t, n).Limit(1).Scan(&row)
	if result.Error != nil {
		return prior{}, ErrUnavailable
	}
	if result.RowsAffected != 1 || row.handle(r) != id {
		return prior{}, ErrDenied
	}
	return row, nil
}

func History(db *gorm.DB, r Run, before string, limit int) ([]HistoryImage, error) {
	if r.ConversationID == "" || r.Origin == harness.OriginDebug || legacy(db) {
		return []HistoryImage{}, nil
	}
	if !r.valid() || r.Kind != "agent" || limit <= 0 || limit > 100 {
		return nil, ErrInvalid
	}
	db = private(db)
	if err := r.check(db); err != nil {
		return nil, err
	}
	q := historyQuery(db, r)
	if before != "" {
		row, err := findHistory(db, r, before)
		if err != nil {
			return nil, err
		}
		q = q.Where("prior.turn<? OR (prior.turn=? AND ref.ordinal>?)", row.Turn, row.Turn, row.Ordinal)
	}
	var rows []prior
	if err := q.Order("prior.turn DESC,ref.ordinal ASC").Limit(limit).Scan(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	result := make([]HistoryImage, 0, len(rows))
	for _, row := range rows {
		result = append(result, HistoryImage{ID: row.handle(r), RunID: row.OriginalRun, Turn: row.Turn, Ordinal: row.Ordinal, Expired: view(row.File, db.NowFunc()).Expired})
	}
	return result, nil
}

// SelectHistory is committed alongside the scheduler's validated tool result.
// It only pins newly chosen images. A replay never extends the source expiry.
func SelectHistory(tx *gorm.DB, r Run, taskID string, ids []string, includeCurrent bool) error {
	if !r.valid() || r.Kind != "agent" || r.ConversationID == "" || r.Origin == harness.OriginDebug || taskID == "" || taskID == root || r.RoleID == "" || r.VersionID == "" || len(ids) == 0 {
		return ErrDenied
	}
	if len(ids) > MaxImages {
		return ErrTooLarge
	}
	tx = private(tx)
	if err := r.check(tx); err != nil {
		return err
	}
	existing, err := selection(tx, r, taskID, includeCurrent)
	if err != nil {
		return err
	}
	var total int64
	seen := map[string]bool{}
	for _, v := range existing {
		total += v.SizeBytes
		if v.ParentRefID != nil && v.Source != turn {
			seen[*v.ParentRefID] = true
		}
	}
	var refs []model.Ref
	for _, id := range ids {
		p, err := findHistory(tx, r, id)
		if err != nil {
			return err
		}
		if seen[p.RefID] {
			continue
		}
		seen[p.RefID] = true
		var f model.File
		if err := r.owned(tx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND conversation_id=?", p.ID, r.ConversationID).Take(&f).Error; err != nil {
			return ErrDenied
		}
		if !available(f) || f.Status != model.Bound || !f.ExpiresAt.After(tx.NowFunc()) {
			return ErrExpired
		}
		total += f.SizeBytes
		if len(existing)+len(refs) >= MaxImages || total > MaxTotalBytes {
			return ErrTooLarge
		}
		ref := r.newRef(f, taskID, "history:"+strconv.Itoa(p.Turn), p.Ordinal, tx.NowFunc())
		ref.ParentRefID = &p.RefID
		refs = append(refs, ref)
	}
	if len(refs) > 0 && tx.Create(&refs).Error != nil {
		return ErrUnavailable
	}
	return nil
}
