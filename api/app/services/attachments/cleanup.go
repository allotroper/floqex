package attachments

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func ServeCleanup(ctx context.Context, db *gorm.DB) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		if err := Cleanup(ctx, db, 64); err != nil && ctx.Err() == nil {
			slog.Warn("chat attachment cleanup incomplete")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Durable queues, paused tasks and approval waits have no lease deadline. A
// failed lookup must never be interpreted as proof a task reached a terminal state.
func occupied(tx *gorm.DB, f model.File, ref model.Ref, now time.Time) (bool, error) {
	var q *gorm.DB
	switch ref.RunKind {
	case "workflow":
		return ref.LeaseUntil == nil || ref.LeaseUntil.Add(leaseTTL).After(now), nil
	case "agent":
		q = tx.Table("harness_runs").Where("id=? AND workspace_id=? AND app_id=? AND user_id=? AND origin=?", ref.RunID, f.WorkspaceID, f.AppID, f.ActorID, f.Origin)
	case "async":
		q = tx.Table("api_workflow_runs").Where("id=? AND workspace_id=? AND app_id=? AND key_id=?", ref.RunID, f.WorkspaceID, f.AppID, f.ActorID)
	default:
		return true, ErrInvalid
	}
	var run struct{ Status string }
	if err := q.Select("status").Take(&run).Error; err != nil {
		return true, err
	}
	switch run.Status {
	case "succeeded", "failed", "canceled", "timeout":
		return false, nil
	default:
		return true, nil
	}
}

func reserveDelete(db *gorm.DB, id string) (model.File, error) {
	var pending model.File
	err := db.Transaction(func(tx *gorm.DB) error {
		now := tx.NowFunc().UTC()
		// Serialize retirements of the same object. The oldest row is a stable
		// lock even after it becomes a tombstone. Always lock in ID order.
		key := tx.Model(&model.File{}).Select("object_key").Where("id=?", id)
		var first model.File
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("object_key = (?)", key).Order("id").Take(&first).Error; err != nil {
			return err
		}
		var f model.File
		result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND status<>? AND expires_at<=? AND (retry_at IS NULL OR retry_at<=?)", id, model.Deleted, now, now).Take(&f)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil
		}
		if result.Error != nil {
			return result.Error
		}
		var refs []model.Ref
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("attachment_id=? AND active=?", id, true).Find(&refs).Error; err != nil {
			return err
		}
		for _, ref := range refs {
			busy, err := occupied(tx, f, ref, now)
			if err != nil {
				return err
			}
			if busy {
				if now.Sub(f.ExpiresAt) > 24*time.Hour {
					slog.Warn("expired chat image retained for unfinished task", "kind", ref.RunKind)
				}
				// Give other expired images a chance to move through a bounded batch.
				return tx.Model(&f).Update("retry_at", now.Add(time.Minute)).Error
			}
		}
		if len(refs) > 0 {
			if err := tx.Model(&model.Ref{}).Where("attachment_id=? AND active=?", id, true).Update("active", false).Error; err != nil {
				return err
			}
		}
		// Reuse locks its source row before it creates a new handle. Once the
		// last row is marked deleting, no new handle can point at this key.
		var other model.File
		live := tx.Select("id").Where("object_key=? AND id<>? AND status<>?", f.ObjectKey, f.ID, model.Deleted).
			Limit(1).Find(&other)
		if live.Error != nil {
			return live.Error
		}
		if live.RowsAffected != 0 {
			return tx.Model(&f).Updates(map[string]any{"status": model.Deleted, "deleted_at": now, "retry_at": nil}).Error
		}
		f.DeleteAttempts++
		pending = f
		return tx.Model(&f).Updates(map[string]any{"status": model.Deleting, "delete_attempts": f.DeleteAttempts, "retry_at": now.Add(2 * time.Minute)}).Error
	})
	return pending, err
}

func dispose(ctx context.Context, db *gorm.DB, f model.File) error {
	o, err := objects(ctx)
	if err == nil {
		del, cancel := context.WithTimeout(ctx, 20*time.Second)
		if f.Kind == "file" || f.Kind == "document" {
			err = o.Delete(del, f.ObjectKey+derivedSuffix)
			if minio.ToErrorResponse(err).Code == "NoSuchKey" || errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		if err == nil {
			err = o.Delete(del, f.ObjectKey)
		}
		cancel()
	}
	now := db.NowFunc().UTC()
	q := db.Model(&f).Where("status=? AND delete_attempts=?", model.Deleting, f.DeleteAttempts)
	if err == nil || minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return q.Updates(map[string]any{"status": model.Deleted, "deleted_at": now, "retry_at": nil}).Error
	}
	if f.DeleteAttempts >= 3 {
		slog.Warn("chat image deletion repeatedly failed", "attempts", f.DeleteAttempts)
	}
	delay := time.Minute << min(f.DeleteAttempts-1, 10)
	if e := q.Update("retry_at", now.Add(delay)).Error; e != nil {
		return e
	}
	return ErrUnavailable
}

// Cleanup performs a single bounded pass. Object I/O never holds a DB lock.
func Cleanup(ctx context.Context, db *gorm.DB, limit int) error {
	if limit < 1 {
		return ErrInvalid
	}
	db = private(db.WithContext(ctx))
	now := db.NowFunc().UTC()
	var ids []string
	if err := db.Model(&model.Import{}).Where("lease_until<=? AND (status<>'working' OR created_at<=?)", now, now.Add(-24*time.Hour)).Order("lease_until").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) > 0 {
		if err := db.Where("id IN ? AND lease_until<=?", ids, now).Delete(&model.Import{}).Error; err != nil {
			return err
		}
	}
	ids = nil
	if err := db.Model(&model.File{}).Where("status<>? AND expires_at<=? AND (retry_at IS NULL OR retry_at<=?)", model.Deleted, now, now).
		Order("expires_at,id").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failure error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f, err := reserveDelete(db, id)
		if err == nil && f.ID != "" {
			err = dispose(ctx, db, f)
		}
		if err != nil {
			failure = err
		}
	}
	return failure
}
