package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type adminKey struct{}

// WithSystemAdmin is used only by the authenticated administration routes.
// Supplying workspace 0 alone never grants access, even for a workspace owner.
func WithSystemAdmin(ctx context.Context, adminID string) context.Context {
	return context.WithValue(ctx, adminKey{}, adminID)
}

func catalogAccess(db *gorm.DB, workspaceID, userID string) (bool, error) {
	if workspaceID != SystemWorkspaceID {
		return access(db, workspaceID, userID)
	}
	if !validID(userID) || db.Statement.Context.Value(adminKey{}) != userID {
		return false, ErrDenied
	}
	return true, nil
}

// Current versions only. Both sides of the version relation must match.
func current(db *gorm.DB, ids []string) *gorm.DB {
	return db.Table("mcp_tools AS t").
		Select("t.id, t.connection_id, t.name, t.version_id, v.description, v.input_schema, v.enabled, v.policy, v.effect").
		Joins("JOIN mcp_connections AS c ON c.id=t.connection_id AND c.generation=t.generation").
		Joins("JOIN mcp_tool_versions AS v ON t.version_id=v.id AND t.id=v.tool_id").
		Where("t.connection_id IN ? AND t.present=?", ids, true)
}

type toolRow struct {
	Generation                                                                  int64
	ID, ConnectionID, Name, VersionID, Description, InputSchema, Policy, Effect string
	Enabled                                                                     bool
}

func views(db *gorm.DB, workspaceID, userID string, manager bool, rows []model.Connection) ([]Connection, error) {
	items := make([]Connection, 0, len(rows))
	if len(rows) == 0 {
		return items, nil
	}
	ids := make([]string, 0, len(rows))
	index := make(map[string]int, len(rows))
	for _, c := range rows {
		ids = append(ids, c.ID)
		index[c.ID] = len(items)
		v := Connection{ID: c.ID, Scope: "workspace", Name: c.Name, AuthMode: c.AuthMode,
			Enabled: c.Enabled, Revision: c.Revision, Tools: []Tool{}}
		if c.WorkspaceID == SystemWorkspaceID {
			v.Scope = "builtin"
		}
		if c.WorkspaceID == workspaceID {
			v.Endpoint = c.Endpoint
			v.CredentialConfigured = manager && c.AuthMode == "service" && c.ServiceToken != ""
		}
		items = append(items, v)
	}
	var owned []string
	if err := db.Model(&model.Credential{}).Where("workspace_id=? AND connection_id IN ? AND user_id=?", workspaceID, ids, userID).
		Pluck("connection_id", &owned).Error; err != nil {
		return nil, err
	}
	for _, id := range owned {
		if i, ok := index[id]; ok && items[i].AuthMode == "personal" {
			items[i].CredentialConfigured = true
		}
	}
	var tools []toolRow
	if err := current(db, ids).Order("t.name").Scan(&tools).Error; err != nil {
		return nil, err
	}
	for _, t := range tools {
		c := &items[index[t.ConnectionID]]
		if workspaceID != SystemWorkspaceID && c.Scope == "builtin" &&
			(!t.Enabled || t.Policy == "deny" || !validPolicy(t.Policy, t.Effect) || toolargs.Check(json.RawMessage(t.InputSchema)) != nil) {
			continue
		}
		c.Tools = append(c.Tools, Tool{ID: t.ID, Name: t.Name, VersionID: t.VersionID, Description: t.Description, InputSchema: json.RawMessage(t.InputSchema), Policy: t.Policy, Effect: t.Effect, Enabled: t.Enabled})
	}
	if workspaceID != SystemWorkspaceID {
		items = slices.DeleteFunc(items, func(c Connection) bool {
			return c.Scope == "builtin" && (!c.Enabled || len(c.Tools) == 0)
		})
	}
	return items, nil
}

// Workspace callers can see enabled system connections only when listing or
// changing their own credential. All management and discovery is owner-only.
func connections(db *gorm.DB, workspaceID string, shared bool) *gorm.DB {
	if shared && workspaceID != SystemWorkspaceID {
		return db.Where("(workspace_id=? OR (workspace_id=? AND enabled=?))", workspaceID, SystemWorkspaceID, true)
	}
	return db.Where("workspace_id=?", workspaceID)
}

func List(db *gorm.DB, workspaceID, userID string) (Catalog, error) {
	manager, err := catalogAccess(db, workspaceID, userID)
	if err != nil {
		return Catalog{}, err
	}
	var rows []model.Connection
	if err = connections(db, workspaceID, true).Order("id").Find(&rows).Error; err != nil {
		return Catalog{}, err
	}
	items, err := views(db, workspaceID, userID, manager, rows)
	return Catalog{CanManage: manager, Connections: items}, err
}

func get(db *gorm.DB, workspaceID, id string, revision int64, shared bool) (model.Connection, error) {
	var c model.Connection
	if !validID(id) || revision < 1 {
		return c, ErrInvalid
	}
	err := connections(db, workspaceID, shared).Where("id=?", id).Take(&c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return c, ErrDenied
	}
	if err == nil && c.Revision != revision {
		return c, ErrConflict
	}
	return c, err
}

func changed(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// Edit under a per-connection lock. Personal credential edits use the same
// lock so an endpoint change cannot race with saving a token for the old host.
// They never bump the shared revision or reveal another member's activity.
func edit(db *gorm.DB, workspaceID, userID, id string, revision int64, personalOnly bool, apply func(*gorm.DB, *model.Connection) error) (Connection, error) {
	var out Connection
	err := db.Transaction(func(tx *gorm.DB) error {
		manager, err := catalogAccess(tx, workspaceID, userID)
		if err != nil {
			return err
		}
		if !manager && !personalOnly {
			return ErrDenied
		}
		var c model.Connection
		if id == "" {
			if revision != 0 || personalOnly {
				return ErrInvalid
			}
			c = model.Connection{ID: snowflake.GetStringID(), WorkspaceID: workspaceID}
		} else {
			c, err = get(tx.Clauses(clause.Locking{Strength: "UPDATE"}), workspaceID, id, revision, personalOnly)
			if err != nil {
				return err
			}
		}
		if err = apply(tx, &c); err != nil {
			return err
		}
		if !personalOnly {
			c.Revision++
			if id == "" {
				err = tx.Create(&c).Error
			} else {
				err = changed(tx.Model(&c).Where("workspace_id=? AND revision=?", workspaceID, revision).
					Select("Name", "AuthMode", "Endpoint", "Enabled", "Revision", "ServiceToken", "Generation", "UpdatedAt").Updates(&c))
			}
			if err != nil {
				return err
			}
		}
		v, err := views(tx, workspaceID, userID, manager, []model.Connection{c})
		if err != nil {
			return err
		}
		if len(v) != 1 {
			// Roll back credential edits for unpublished system connections.
			return ErrDenied
		}
		out = v[0]
		return nil
	})
	return out, err
}

func Save(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, in ConnectionInput) (Connection, error) {
	cl := client(ctx)
	return edit(db.WithContext(ctx), workspaceID, userID, id, in.Revision, false, func(tx *gorm.DB, c *model.Connection) error {
		name := strings.TrimSpace(in.Name)
		if name == "" || !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 || utf8.RuneCountInString(name) > 80 ||
			in.Enabled == nil || (in.AuthMode != "service" && in.AuthMode != "personal") || (in.AuthMode == "personal" && in.Token != nil) {
			return ErrInvalid
		}
		reset := id != "" && (c.Endpoint != in.Endpoint || c.AuthMode != in.AuthMode || in.Token != nil)
		// Allow an unchanged destination to be taken offline even after it
		// was removed from the server allowlist. Re-enabling always validates.
		if err := cl.ValidateEndpoint(in.Endpoint); err != nil && (id == "" || reset || *in.Enabled) {
			if errors.Is(err, mcpclient.ErrDisabled) {
				return ErrDisabled
			}
			return ErrInvalid
		}
		if reset {
			// A system connection can have credentials in many workspaces.
			credentials := tx.Where("connection_id=?", id)
			if workspaceID != SystemWorkspaceID {
				credentials = credentials.Where("workspace_id=?", workspaceID)
			}
			if err := credentials.Delete(&model.Credential{}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.Tool{}).Where("connection_id=? AND present=?", id, true).Update("present", false).Error; err != nil {
				return err
			}
			c.ServiceToken = ""
			c.Generation++
		} else if id != "" && c.Enabled != *in.Enabled {
			if err := rotate(tx, id); err != nil {
				return err
			}
		}
		c.Name, c.Endpoint, c.AuthMode, c.Enabled = name, in.Endpoint, in.AuthMode, *in.Enabled
		if in.Token != nil {
			token, err := seal(cl, *c, "", *in.Token)
			if err != nil {
				return err
			}
			c.ServiceToken = token
		}
		return nil
	})
}

func SaveCredential(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, revision int64, token string) (Connection, error) {
	return edit(db.WithContext(ctx), workspaceID, userID, id, revision, true, func(tx *gorm.DB, c *model.Connection) error {
		if c.AuthMode != "personal" {
			return ErrDenied
		}
		principal := *c
		principal.WorkspaceID = workspaceID
		if token == "" {
			return personal(tx, principal, userID).Delete(&model.Credential{}).Error
		}
		sealed, err := seal(client(ctx), principal, userID, token)
		if err != nil {
			return err
		}
		row := model.Credential{WorkspaceID: workspaceID, ConnectionID: id, UserID: userID, Token: sealed}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}, {Name: "connection_id"}, {Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"token", "updated_at"})}).Create(&row).Error
	})
}
