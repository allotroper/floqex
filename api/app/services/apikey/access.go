package apikey

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	model "github.com/allotroper/floqex/api/app/models/apikey"
	"github.com/allotroper/floqex/api/app/models/core_app"
	membership "github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	prefix      = "flq_"
	secretBytes = 32
)

func private(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{Logger: logger.Discard}) }

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func validScopes(scopes []string) bool {
	for i, scope := range scopes {
		switch scope {
		case ScopeRead, ScopeRun, ScopeRunsRead, ScopeRunsApprove:
		default:
			return false
		}
		if slices.Contains(scopes[:i], scope) {
			return false
		}
	}
	return len(scopes) > 0
}

// Validate both writes and stored grants. A non-nil app_scopes map never
// inherits global permissions, even if a row is empty or malformed.
func validGrants(scopes []string, allApps bool, ids []string, appScopes map[string][]string) bool {
	if appScopes != nil {
		if len(appScopes) == 0 || allApps || len(ids) != 0 || len(scopes) != 0 {
			return false
		}
		for id, row := range appScopes {
			if !validID(id) || !validScopes(row) {
				return false
			}
		}
		return true
	}
	if !validScopes(scopes) {
		return false
	}
	if allApps {
		return len(ids) == 0
	}
	for _, id := range ids {
		if !validID(id) {
			return false
		}
	}
	return len(ids) > 0
}

// A non-nil empty allowlist must never fall back to all apps.
func publishedQuery(db *gorm.DB, workspaceID string, ids []string) (*gorm.DB, error) {
	if !validID(workspaceID) {
		return nil, ErrDenied
	}
	q := db.Table("core_apps AS a").
		Joins(`JOIN core_app_releases AS r ON r.app_id=a.id AND r.workspace_id=a.workspace_id
			AND (r.mode=a.mode OR (a.mode=? AND r.mode=''))`, core_app.AppModeWorkflow).
		Joins("LEFT JOIN core_app_versions AS v ON v.id=r.version_id AND v.app_id=a.id AND v.workspace_id=a.workspace_id AND v.mode=a.mode").
		Where("a.workspace_id=? AND r.enabled=?", workspaceID, true).
		Where("(a.mode=? AND r.override_configs IS NOT NULL) OR (a.mode=? AND v.id IS NOT NULL)", core_app.AppModeWorkflow, core_app.AppModeHarness)
	if ids != nil {
		q = q.Where("a.id IN ?", ids)
	}
	return q.Order("a.name, a.id"), nil
}

func PublishedApps(db *gorm.DB, workspaceID string, ids []string) ([]App, error) {
	q, err := publishedQuery(db, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	apps := []App{}
	err = q.Select("a.id, a.name, a.mode").Find(&apps).Error
	return apps, err
}

type PublishedRelease struct {
	App
	OverrideConfigs []byte `json:"-"`
	HarnessSnapshot string `json:"-"`
}

// Only the catalog needs workflow snapshots. Authorization and worker
// rechecks should never fetch or decode them.
func PublishedReleases(db *gorm.DB, workspaceID string, ids []string) ([]PublishedRelease, error) {
	q, err := publishedQuery(db, workspaceID, ids)
	if err != nil {
		return nil, err
	}
	var rows []PublishedRelease
	err = q.Select("a.id, a.name, a.mode, r.override_configs, CASE WHEN a.mode=? THEN v.snapshot ELSE '' END AS harness_snapshot", core_app.AppModeHarness).Find(&rows).Error
	return rows, err
}

func managers(db *gorm.DB) *gorm.DB {
	return db.Table("workspace_has_users AS m").
		Select("m.id, m.workspace_id, m.user_id, u.session_version").
		Joins("JOIN users AS u ON u.id=m.user_id").
		Joins("JOIN workspaces AS w ON w.id=m.workspace_id").
		Where("m.role IN ? AND u.disabled_at IS NULL AND u.must_change_password=?", []string{membership.RoleAdmin, membership.RoleOwner}, false)
}

type issuer struct {
	ID             string
	SessionVersion int64
}

func manager(db *gorm.DB, workspaceID, userID string) (issuer, error) {
	if !validID(workspaceID) || !validID(userID) {
		return issuer{}, ErrDenied
	}
	var current issuer
	err := managers(db).Where("m.workspace_id=? AND m.user_id=?", workspaceID, userID).Take(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return issuer{}, ErrDenied
	}
	return current, err
}

func Manageable(db *gorm.DB, workspaceID, userID string) (bool, error) {
	_, err := manager(db, workspaceID, userID)
	if errors.Is(err, ErrDenied) {
		return false, nil
	}
	return err == nil, err
}

type record struct {
	model.Key
	IssuerValid bool
}

func (r record) catalogIDs() []string {
	if r.AppScopes == nil {
		return r.AppIDs
	}
	var ids []string
	for id, scopes := range r.AppScopes {
		if slices.Contains(scopes, ScopeRead) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// Match the original membership and account version. A new invitation or
// password reset cannot resurrect an old key. Keep invalid keys revocable.
func keys(db *gorm.DB) *gorm.DB {
	return private(db).Table("api_keys AS k").
		Select("k.*, issuer.id IS NOT NULL AS issuer_valid").
		Joins("LEFT JOIN (?) AS issuer ON issuer.id=k.membership_id AND issuer.workspace_id=k.workspace_id AND issuer.user_id=k.issuer_id AND issuer.session_version=k.session_version", managers(db))
}

func authorize(db *gorm.DB, q *gorm.DB, scope, appID string) (Principal, int64, error) {
	var key record
	err := q.Where("k.enabled=?", true).Take(&key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !key.IssuerValid) {
		return Principal{}, 0, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, 0, err
	}
	if !validGrants(key.Scopes, key.AllApps, key.AppIDs, key.AppScopes) {
		return Principal{}, 0, ErrDenied
	}
	if key.AppScopes == nil && !slices.Contains(key.Scopes, scope) {
		return Principal{}, 0, ErrDenied
	}
	p := Principal{KeyID: key.ID, WorkspaceID: key.WorkspaceID, UserID: key.IssuerID}
	switch scope {
	case ScopeRead:
		if appID != "" {
			return Principal{}, 0, ErrDenied
		}
		p.AllApps, p.AppIDs = key.AllApps, key.catalogIDs()
		if !p.AllApps && len(p.AppIDs) == 0 {
			return Principal{}, 0, ErrDenied
		}
	case ScopeRun, ScopeRunsRead, ScopeRunsApprove:
		allowed := key.AllApps || slices.Contains(key.AppIDs, appID)
		grants := key.Scopes
		if key.AppScopes != nil {
			grants = key.AppScopes[appID]
			allowed = slices.Contains(grants, scope)
		}
		// A suspended run must still be authorized. Check both operations
		// against the same row and revision, including during dispatch.
		if !validID(appID) || !allowed || scope == ScopeRunsApprove && !slices.Contains(grants, ScopeRun) {
			return Principal{}, 0, ErrDenied
		}
		apps, err := PublishedApps(db, key.WorkspaceID, []string{appID})
		if err != nil {
			return Principal{}, 0, err
		}
		if len(apps) != 1 || (scope == ScopeRunsApprove && apps[0].Mode != core_app.AppModeHarness) {
			return Principal{}, 0, ErrDenied
		}
		p.AppMode, p.AppIDs = apps[0].Mode, []string{appID}
	default:
		return Principal{}, 0, ErrDenied
	}
	return p, key.Revision, nil
}

func Authenticate(db *gorm.DB, token, scope, appID string) (Principal, error) {
	if !strings.HasPrefix(token, prefix) || len(token) != len(prefix)+base64.RawURLEncoding.EncodedLen(secretBytes) {
		return Principal{}, ErrUnauthorized
	}
	p, revision, err := authorize(db, keys(db).Where("k.digest=?", digest(token)), scope, appID)
	if err != nil {
		return Principal{}, err
	}
	// A concurrent edit or revocation invalidates the decision just made.
	result := private(db).Model(&model.Key{}).Where("id=? AND revision=? AND enabled=?", p.KeyID, revision, true).
		UpdateColumn("last_used_at", time.Now())
	if result.Error != nil {
		return Principal{}, result.Error
	}
	if result.RowsAffected != 1 {
		return Principal{}, ErrUnauthorized
	}
	return p, nil
}

// AuthorizeRun rechecks the worker's stored key binding without accepting
// client credentials or counting background work as external usage.
func AuthorizeRun(db *gorm.DB, keyID, workspaceID, appID string) (Principal, error) {
	return authorizeStored(db, keyID, workspaceID, appID, ScopeRun)
}

// AuthorizeRunRead rechecks an open result stream independently of run permission.
func AuthorizeRunRead(db *gorm.DB, keyID, workspaceID, appID string) (Principal, error) {
	return authorizeStored(db, keyID, workspaceID, appID, ScopeRunsRead)
}

// AuthorizeApproval rechecks the run and confirmation grants together.
// The caller still verifies run ownership and tool policy.
func AuthorizeApproval(db *gorm.DB, keyID, workspaceID, appID string) (Principal, error) {
	return authorizeStored(db, keyID, workspaceID, appID, ScopeRunsApprove)
}

func authorizeStored(db *gorm.DB, keyID, workspaceID, appID, scope string) (Principal, error) {
	if !validID(keyID) || !validID(workspaceID) {
		return Principal{}, ErrDenied
	}
	q := keys(db).Where("k.id=? AND k.workspace_id=?", keyID, workspaceID)
	if scope == ScopeRunsApprove {
		// Keep grants stable until the transaction stores the decision.
		q = q.Clauses(clause.Locking{Strength: "SHARE", Table: clause.Table{Name: "k"}})
	}
	p, _, err := authorize(db, q, scope, appID)
	if errors.Is(err, ErrUnauthorized) {
		return Principal{}, ErrDenied
	}
	return p, err
}
