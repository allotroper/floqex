package apikey

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
)

func (r record) view() View {
	return View{
		ID: r.ID, Name: r.Name, MaskedKey: r.MaskedKey, Scopes: r.Scopes, AppIDs: r.AppIDs,
		Enabled: r.Enabled, IssuerValid: r.IssuerValid, Revision: r.Revision, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt,
	}
}

func List(db *gorm.DB, workspaceID, userID string) ([]View, error) {
	if _, err := manager(db, workspaceID, userID); err != nil {
		return nil, err
	}
	var rows []record
	if err := keys(db).Where("k.workspace_id=?", workspaceID).Order("k.created_at DESC, k.id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]View, len(rows))
	for i, r := range rows {
		items[i] = r.view()
	}
	return items, nil
}

func (in *Input) validate(db *gorm.DB, workspaceID string, current *record) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 64 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
		len(in.Scopes) == 0 || len(in.AppIDs) == 0 {
		return ErrInvalid
	}
	for i, scope := range in.Scopes {
		switch scope {
		case ScopeRead, ScopeRun, ScopeRunsRead:
		default:
			return ErrInvalid
		}
		if slices.Contains(in.Scopes[:i], scope) {
			return ErrInvalid
		}
	}
	// An unpublished app must not prevent an administrator from disabling
	// an existing key. Re-enabling requires a fresh check of every app.
	if current != nil && !*in.Enabled && slices.Equal(current.AppIDs, in.AppIDs) {
		return nil
	}
	for _, id := range in.AppIDs {
		if !validID(id) {
			return ErrInvalid
		}
	}
	apps, err := PublishedApps(db, workspaceID, in.AppIDs)
	if err != nil {
		return err
	}
	// There is at most one live release per app, so this also rejects duplicates.
	if len(apps) != len(in.AppIDs) {
		return ErrInvalid
	}
	return nil
}

func Create(db *gorm.DB, workspaceID, userID string, in Input) (View, string, error) {
	var r record
	var token string
	err := private(db).Transaction(func(tx *gorm.DB) error {
		actor, err := manager(tx, workspaceID, userID)
		if err != nil {
			return err
		}
		if in.Revision != 0 {
			return ErrInvalid
		}
		if err = in.validate(tx, workspaceID, nil); err != nil {
			return err
		}
		var secret [secretBytes]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		token = prefix + base64.RawURLEncoding.EncodeToString(secret[:])
		r.IssuerValid = true
		r.Key = model.Key{
			ID: snowflake.GetStringID(), WorkspaceID: workspaceID, IssuerID: userID,
			MembershipID: actor.ID, SessionVersion: actor.SessionVersion,
			Name: in.Name, Scopes: in.Scopes, AppIDs: in.AppIDs, Revision: 1, Enabled: in.Enabled == nil || *in.Enabled,
			Digest: digest(token), MaskedKey: token[:len(prefix)+4] + "••••" + token[len(token)-4:],
		}
		return tx.Create(&r.Key).Error
	})
	if err != nil {
		return View{}, "", err
	}
	return r.view(), token, nil
}

func existing(tx *gorm.DB, workspaceID, userID, id string, revision int64) (record, error) {
	if _, err := manager(tx, workspaceID, userID); err != nil {
		return record{}, err
	}
	if !validID(id) || revision <= 0 {
		return record{}, ErrInvalid
	}
	var r record
	err := keys(tx).Where("k.workspace_id=? AND k.id=?", workspaceID, id).Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return record{}, ErrNotFound
	}
	if err != nil {
		return record{}, err
	}
	if r.Revision != revision {
		return record{}, ErrConflict
	}
	return r, nil
}

func checkWrite(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func Update(db *gorm.DB, workspaceID, userID, id string, in Input) (View, error) {
	var updated View
	err := private(db).Transaction(func(tx *gorm.DB) error {
		r, err := existing(tx, workspaceID, userID, id, in.Revision)
		if err != nil {
			return err
		}
		if in.Enabled == nil {
			return ErrInvalid
		}
		if *in.Enabled && !r.IssuerValid {
			return ErrDenied
		}
		if err = in.validate(tx, workspaceID, &r); err != nil {
			return err
		}
		r.Name, r.Scopes, r.AppIDs, r.Enabled = in.Name, in.Scopes, in.AppIDs, *in.Enabled
		r.Revision++
		result := tx.Model(&r.Key).Where("workspace_id=? AND revision=?", workspaceID, in.Revision).
			Select("Name", "Scopes", "AppIDs", "Enabled", "Revision").Updates(&r.Key)
		if err = checkWrite(result); err != nil {
			return err
		}
		updated = r.view()
		return nil
	})
	return updated, err
}

func Revoke(db *gorm.DB, workspaceID, userID, id string, revision int64) error {
	return private(db).Transaction(func(tx *gorm.DB) error {
		if _, err := existing(tx, workspaceID, userID, id, revision); err != nil {
			return err
		}
		return checkWrite(tx.Where("workspace_id=? AND id=? AND revision=?", workspaceID, id, revision).Delete(&model.Key{}))
	})
}
