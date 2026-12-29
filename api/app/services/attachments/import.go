package attachments

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	model "github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/filepolicy"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const importLease = 2 * time.Minute

// Prepare runs after checking the durable request receipt, before the admission
// transaction. It never puts remote URLs into the execution payload.
func Prepare(ctx context.Context, db *gorm.DB, s Scope, requestID, digest string, in Inputs) (Inputs, error) {
	if len(in) == 0 {
		return nil, nil
	}
	db = private(db.WithContext(ctx))
	settings, err := filepolicy.System(db)
	if err != nil || !settings.AllowsImages(s.WorkspaceID) {
		return nil, ErrDenied
	}
	limits := settings.FileLimits
	if limits == nil || !limits.ValidChat() {
		return nil, ErrUnavailable
	}
	if err := checkAttachmentCount(in, limits.MaxFiles); err != nil {
		return nil, err
	}
	if err := s.check(db); err != nil {
		return nil, err
	}
	hasURL := false
	for i, v := range in {
		if v.Type == "document" && s.Origin != harness.OriginPlaza {
			return nil, invalidAt(i, errDocumentOrigin)
		}
		if !v.valid() || v.URL != "" && s.Origin != harness.OriginAPI {
			return nil, invalidAt(i, ErrInvalid)
		}
		hasURL = hasURL || v.URL != ""
	}
	out := append(Inputs(nil), in...)
	var claim model.Import
	ids := make([]string, len(out))
	if hasURL && requestID != "" {
		if digest == "" || len(requestID) > 128 {
			return nil, ErrInvalid
		}
		var err error
		claim, err = claimImport(db, s, requestID, digest)
		if err != nil {
			return nil, err
		}
		if claim.Resolved != "" && (json.Unmarshal([]byte(claim.Resolved), &ids) != nil || len(ids) != len(out)) {
			return nil, ErrUnavailable
		}
	}
	fail := func(i int, err error) (Inputs, error) {
		if claim.ID != "" && claim.Status == "working" {
			// Explicit failure frees the request. A crashed owner leaves its partial
			// progress in the table for a fenced retry.
			finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			db.WithContext(finish).Where("id=? AND lease_epoch=? AND status='working'", claim.ID, claim.LeaseEpoch).Delete(&model.Import{})
		}
		return nil, invalidAt(i, err)
	}
	var total, imageBytes int64
	for i, v := range out {
		var f model.File
		if v.URL != "" && ids[i] == "" {
			if claim.ID != "" && claim.Status != "working" {
				return nil, ErrConflict
			}
			body, typ, err := download(ctx, v.URL, MaxTotalBytes-imageBytes)
			if err != nil {
				return fail(i, err)
			}
			f, err = saveImage(ctx, db, s, body, typ)
			if err != nil {
				return fail(i, err)
			}
			ids[i] = f.FileID
			if claim.ID != "" {
				if err := progress(db, claim, ids, "working"); err != nil {
					return nil, err
				}
			}
		} else {
			if v.URL == "" {
				ids[i] = v.FileID
			}
			err := s.owned(db).Where("file_id=?", ids[i]).Take(&f).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return fail(i, ErrDenied)
			}
			if err != nil {
				return fail(i, ErrUnavailable)
			}
			if f.Kind != v.Type {
				return fail(i, ErrDenied)
			}
			if !available(f) || !f.ExpiresAt.After(db.NowFunc()) {
				return fail(i, ErrExpired)
			}
		}
		total += f.SizeBytes
		if v.Type == "image" {
			imageBytes += f.SizeBytes
		}
		if imageBytes > MaxTotalBytes || total > limits.MaxTotalBytes || v.Type != "image" && f.SizeBytes > limits.MaxBytes {
			return fail(i, ErrTooLarge)
		}
		out[i] = Input{Type: v.Type, Field: v.Field, FileID: f.FileID, importID: claim.ID}
	}
	if claim.ID != "" && claim.Status == "working" {
		if err := progress(db, claim, ids, "ready"); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func claimImport(db *gorm.DB, s Scope, requestID, digest string) (model.Import, error) {
	row := model.Import{ID: snowflake.GetStringID(), WorkspaceID: s.WorkspaceID, AppID: s.AppID, ActorID: s.ActorID, Origin: s.Origin, RequestID: requestID, Digest: checksum([]byte(digest)), LeaseEpoch: 1, LeaseUntil: db.NowFunc().UTC().Add(importLease), Status: "working"}
	err := db.Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if res.Error != nil {
			return ErrUnavailable
		}
		if res.RowsAffected == 1 {
			return nil
		}
		var old model.Import
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND app_id=? AND actor_id=? AND origin=? AND request_id=?", s.WorkspaceID, s.AppID, s.ActorID, s.Origin, requestID).Take(&old).Error
		if err != nil {
			return ErrUnavailable
		}
		if old.Digest != row.Digest {
			return ErrConflict
		}
		row = old
		if old.Status == "ready" || old.Status == "accepted" {
			return nil
		}
		if old.LeaseUntil.After(tx.NowFunc()) {
			return ErrConflict
		}
		row.LeaseEpoch++
		row.LeaseUntil = tx.NowFunc().UTC().Add(importLease)
		res = tx.Model(&old).Where("lease_epoch=?", old.LeaseEpoch).Updates(map[string]any{"lease_epoch": row.LeaseEpoch, "lease_until": row.LeaseUntil})
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
	return row, err
}

func progress(db *gorm.DB, claim model.Import, ids []string, status string) error {
	body, _ := json.Marshal(ids)
	deadline := db.NowFunc().UTC().Add(importLease)
	if status == "ready" {
		deadline = db.NowFunc().UTC().Add(24 * time.Hour)
	}
	res := db.Model(&claim).Where("lease_epoch=? AND status='working'", claim.LeaseEpoch).
		Updates(map[string]any{"resolved": string(body), "lease_until": deadline, "status": status})
	if res.Error != nil {
		return ErrUnavailable
	}
	if res.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}
