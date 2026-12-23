package mcp

import (
	"context"
	"encoding/json"

	model "github.com/allotroper/floqex/api/app/models/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
	"github.com/allotroper/floqex/api/library/snowflake"
	"gorm.io/gorm"
)

// Never rewrite reviewed history. The current pointer is moved in the same
// transaction as the connection revision and the immutable version insert.
func version(tx *gorm.DB, t toolRow) error {
	if t.ID == "" {
		t.ID = snowflake.GetStringID()
	}
	v := model.ToolVersion{ID: snowflake.GetStringID(), ToolID: t.ID, Description: t.Description, InputSchema: t.InputSchema, Enabled: t.Enabled, Policy: t.Policy, Effect: t.Effect}
	if err := tx.Create(&v).Error; err != nil {
		return err
	}
	if t.VersionID == "" {
		return tx.Create(&model.Tool{ID: t.ID, ConnectionID: t.ConnectionID, Generation: t.Generation, Name: t.Name, VersionID: v.ID, Present: true}).Error
	}
	return changed(tx.Model(&model.Tool{}).Where("connection_id=? AND id=? AND version_id=?", t.ConnectionID, t.ID, t.VersionID).
		Updates(map[string]any{"version_id": v.ID, "present": true}))
}

func rotate(tx *gorm.DB, id string) error {
	var tools []toolRow
	if err := current(tx, []string{id}).Scan(&tools).Error; err != nil {
		return err
	}
	for _, t := range tools {
		if err := version(tx, t); err != nil {
			return err
		}
	}
	return nil
}

func Review(ctx context.Context, db *gorm.DB, workspaceID, userID, id, toolID string, in ReviewInput) (Connection, error) {
	if !validID(id) || !validID(toolID) || in.Enabled == nil || !validPolicy(in.Policy, in.Effect) {
		return Connection{}, ErrInvalid
	}
	return edit(db.WithContext(ctx), workspaceID, userID, id, in.Revision, false, func(tx *gorm.DB, _ *model.Connection) error {
		var t toolRow
		q := current(tx, []string{id}).Where("t.id=?", toolID).Scan(&t)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return ErrDenied
		}
		if toolargs.Check(json.RawMessage(t.InputSchema)) != nil {
			return ErrInvalid
		}
		if t.Enabled == *in.Enabled && t.Policy == in.Policy && t.Effect == in.Effect {
			return nil
		}
		t.Enabled, t.Policy, t.Effect = *in.Enabled, in.Policy, in.Effect
		return version(tx, t)
	})
}

// Discover outside any database transaction. A member may check only their
// own personal authorization. Only a manager can change a workspace catalog.
func discover(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, revision int64, publish bool) ([]mcpclient.Tool, string, error) {
	manager, err := catalogAccess(db, workspaceID, userID)
	if err != nil {
		return nil, "", err
	}
	if publish && !manager {
		return nil, "", ErrDenied
	}
	c, err := get(db, workspaceID, id, revision, false)
	if err != nil {
		return nil, "", err
	}
	if !c.Enabled || (!manager && c.AuthMode != "personal") {
		return nil, "", ErrDenied
	}
	cl, err := connectionClient(db, c)
	if err != nil {
		return nil, "", err
	}
	cred, err := credentialFor(db, cl, c, credentialWorkspace(db, workspaceID), userID)
	if err != nil {
		return nil, "", err
	}
	tools, err := cl.ListTools(ctx, c.Endpoint, cred.token)
	if err != nil {
		return nil, "", ErrUnavailable
	}
	tools, err = definitions(tools)
	return tools, cred.fingerprint, err
}

func TestConnection(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, revision int64) (int, error) {
	tools, _, err := discover(ctx, db.WithContext(ctx), workspaceID, userID, id, revision, false)
	return len(tools), err
}

func Sync(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, revision int64, preview string) (Connection, error) {
	return SyncWithOptions(ctx, db, workspaceID, userID, id, SyncInput{Revision: revision, PreviewID: preview})
}

func SyncWithOptions(ctx context.Context, db *gorm.DB, workspaceID, userID, id string, in SyncInput) (Connection, error) {
	db = db.WithContext(ctx)
	revision := in.Revision
	tools, fingerprint, err := discover(ctx, db, workspaceID, userID, id, revision, true)
	if err != nil {
		return Connection{}, err
	}
	if previewID(credentialWorkspace(db, workspaceID), userID, fingerprint, revision, tools) != in.PreviewID {
		return Connection{}, ErrConflict
	}
	return edit(db, workspaceID, userID, id, revision, false, func(tx *gorm.DB, c *model.Connection) error {
		// A domain may have been revoked during remote discovery.
		cl, err := connectionClient(tx, *c)
		if err != nil {
			return err
		}
		// Personal credential changes don't advance the shared revision.
		if c.AuthMode == "personal" {
			now, err := credentialFor(tx, cl, *c, credentialWorkspace(tx, workspaceID), userID)
			if err != nil {
				return err
			}
			if now.fingerprint != fingerprint {
				return ErrConflict
			}
		}
		return merge(tx, *c, tools, in.EnableAdded)
	})
}

func merge(tx *gorm.DB, c model.Connection, discovered []mcpclient.Tool, enableAdded bool) error {
	id := c.ID
	byName, err := currentByName(tx, id)
	if err != nil {
		return err
	}
	for _, remote := range discovered {
		t, exists := byName[remote.Name]
		delete(byName, remote.Name)
		if exists && t.matches(remote) {
			continue
		}
		if !exists {
			// A removed tool may return under the same ID. Keep a prior
			// administrator requirement even when it is no longer listed.
			if err := tx.Table("mcp_tools AS t").Select("t.id, t.version_id, v.policy").
				Joins("JOIN mcp_tool_versions AS v ON t.version_id=v.id AND t.id=v.tool_id").
				Where("t.connection_id=? AND t.generation=? AND t.name=?", id, c.Generation, remote.Name).
				Scan(&t).Error; err != nil {
				return err
			}
			t.ConnectionID, t.Generation, t.Name = id, c.Generation, remote.Name
		}
		// Only names absent from the current catalog are additions. A changed
		// definition always needs a fresh review, even during bulk enablement.
		t.Description, t.InputSchema = remote.Description, string(remote.InputSchema)
		t.Effect, t.Enabled = "write", enableAdded && !exists
		if !t.Enabled {
			t.Policy = "deny"
		} else if t.Policy != "admin" {
			t.Policy = "confirm"
		}
		if err := version(tx, t); err != nil {
			return err
		}
	}
	for _, removed := range byName {
		if err := changed(tx.Model(&model.Tool{}).Where("connection_id=? AND id=?", id, removed.ID).Update("present", false)); err != nil {
			return err
		}
	}
	return nil
}
