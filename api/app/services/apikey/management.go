package apikey

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
)

const visibleKeyLength = 12

func (r record) originalIssuer(userID string) bool {
	return r.IssuerValid && r.IssuerID == userID
}

func (r record) view(userID string) View {
	if r.AppIDs == nil {
		r.AppIDs = []string{}
	}
	if r.Scopes == nil {
		r.Scopes = []string{}
	}
	// Legacy masks included a suffix after the bullets. Only display the
	// recorded prefix, without attempting to recover any missing characters.
	visible, _, _ := strings.Cut(r.MaskedKey, "•")
	visible, _, _ = strings.Cut(visible, "…")
	hasSecret := r.SecretCiphertext != ""
	return View{
		ID: r.ID, Name: r.Name, MaskedKey: visible[:min(len(visible), visibleKeyLength)] + "…",
		HasSecret: hasSecret, CanReveal: hasSecret && r.originalIssuer(userID),
		Scopes: r.Scopes, AllApps: r.AllApps, AppIDs: r.AppIDs, AppScopes: r.AppScopes,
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
		items[i] = r.view(userID)
	}
	return items, nil
}

func (in *Input) validate(db *gorm.DB, workspaceID string, current *record) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 64 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
		!validGrants(in.Scopes, in.AllApps, in.AppIDs, in.AppScopes) {
		return ErrInvalid
	}
	if in.AllApps {
		// Keep the explicit grant independent of today's published catalog.
		in.AppIDs = []string{}
		return nil
	}
	ids := in.AppIDs
	if in.AppScopes != nil {
		// Never materialize the union of row permissions in legacy columns.
		in.Scopes, in.AppIDs = []string{}, []string{}
		ids = slices.Sorted(maps.Keys(in.AppScopes))
	}
	// An unpublished app must not prevent an administrator from disabling
	// an existing key. Re-enabling requires a fresh check of every app.
	if current != nil && !current.AllApps && !*in.Enabled && slices.Equal(current.AppIDs, in.AppIDs) &&
		maps.EqualFunc(current.AppScopes, in.AppScopes, slices.Equal[[]string]) {
		return nil
	}
	apps, err := PublishedApps(db, workspaceID, ids)
	if err != nil {
		return err
	}
	// There is at most one live release per app, so this also rejects duplicates.
	if len(apps) != len(ids) {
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
			Name: in.Name, Scopes: in.Scopes, AllApps: in.AllApps, AppIDs: in.AppIDs, AppScopes: in.AppScopes,
			Revision: 1, Enabled: in.Enabled == nil || *in.Enabled,
			Digest: digest(token), MaskedKey: token[:visibleKeyLength] + "…",
		}
		r.SecretCiphertext, err = sealSecret(tx, r.Key, token)
		if err != nil || r.SecretCiphertext == "" {
			return ErrSecretStorage
		}
		return tx.Create(&r.Key).Error
	})
	if err != nil {
		return View{}, "", err
	}
	return r.view(userID), token, nil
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

// Reveal is a management operation. Disabling a key blocks external calls
// without transferring or removing the original issuer's access to its value.
func Reveal(db *gorm.DB, workspaceID, userID, id string, revision int64) (string, error) {
	r, err := existing(private(db), workspaceID, userID, id, revision)
	if err != nil {
		return "", err
	}
	if !r.originalIssuer(userID) {
		return "", ErrDenied
	}
	return openSecret(r.Key)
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
		r.Name, r.Scopes, r.Enabled = in.Name, in.Scopes, *in.Enabled
		r.AllApps, r.AppIDs, r.AppScopes = in.AllApps, in.AppIDs, in.AppScopes
		r.Revision++
		result := tx.Model(&r.Key).Where("workspace_id=? AND revision=?", workspaceID, in.Revision).
			Select("Name", "Scopes", "AllApps", "AppIDs", "AppScopes", "Enabled", "Revision").Updates(&r.Key)
		if err = checkWrite(result); err != nil {
			return err
		}
		updated = r.view(userID)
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
