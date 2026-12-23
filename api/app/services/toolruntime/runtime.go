// Package toolruntime is shared by execution engines. Callers supply a trusted
// scope and hold their run lock during preparation and dispatch reservation.
package toolruntime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"time"

	catalog "github.com/allotroper/floqex/api/app/models/mcp"
	model "github.com/allotroper/floqex/api/app/models/toolruntime"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	Pending     = "pending"
	Approved    = "approved"
	Rejected    = "rejected"
	Expired     = "expired"
	Revoked     = "revoked"
	Ready       = "ready"
	Dispatching = "dispatching"
)

var ErrUnconfirmed = errors.New("tool: unconfirmed external write")

func Alias(b mcp.Binding) string { return "mcp_" + b.ToolID }

// Catalog builds a fresh menu even for roles from a running checkpoint.
// Prepare and Check use the exact version offered to the model instead.
func Catalog(db *gorm.DB, workspace, user string, bindings []mcp.Binding) ([]mcp.Resolved, error) {
	if len(bindings) > 16 {
		return nil, mcp.ErrInvalid
	}
	seen := map[string]bool{}
	var tools []mcp.Resolved
	for _, b := range bindings {
		if seen[b.ToolID] || (b.FollowLatest && b.ToolVersionID != "") {
			return nil, mcp.ErrInvalid
		}
		seen[b.ToolID] = true
		item, err := mcp.Resolve(db, workspace, user, b.Latest())
		if err != nil {
			return nil, err
		}
		tools = append(tools, item)
	}
	return tools, nil
}

// Hash the compact representation also used by JSON checkpoints.
// A private per-call salt prevents guessing low-entropy values from the inbox.
func Digest(salt string, args json.RawMessage) string {
	raw, err := json.Marshal(args)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(append([]byte(salt), raw...))
	return hex.EncodeToString(h[:])
}

var safeKey = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_-]{0,63}$")

// Only names declared by the reviewed schema can enter an approval card.
func keys(schema, args json.RawMessage) string {
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	var input map[string]json.RawMessage
	_ = json.Unmarshal(schema, &s)
	_ = json.Unmarshal(args, &input)
	names := []string{}
	for k := range s.Properties {
		if _, ok := input[k]; ok && safeKey.MatchString(k) {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	data, _ := json.Marshal(names[:min(len(names), 32)])
	return string(data)
}

type Origin struct {
	Engine, WorkspaceID, UserID, AppID, RunID, TaskID, StepID, RoleID, RoleName string
	Round, Slot                                                                 int
	ServiceOnly                                                                 bool
}

func Prepare(tx *gorm.DB, o Origin, bindings []mcp.Binding, alias string, args json.RawMessage, now int64) (model.Invocation, error) {
	var v model.Invocation
	for _, b := range bindings {
		if b.FollowLatest || Alias(b) != alias {
			continue
		}
		t, err := mcp.Resolve(tx, o.WorkspaceID, o.UserID, b)
		if err != nil {
			return v, err
		}
		// Reject before reading any personal credential for a service caller.
		if o.ServiceOnly && t.AuthMode != "service" {
			return v, mcp.ErrDenied
		}
		if toolargs.Validate(t.InputSchema, args) != nil {
			return v, mcp.ErrInvalid
		}
		fingerprint, err := mcp.CredentialFingerprint(tx, o.WorkspaceID, o.UserID, b)
		if err != nil {
			return v, err
		}
		salt := rand.Text()
		v = model.Invocation{
			Engine: o.Engine, WorkspaceID: o.WorkspaceID, UserID: o.UserID, AppID: o.AppID,
			RunID: o.RunID, TaskID: o.TaskID, StepID: o.StepID, Round: o.Round, Slot: o.Slot,
			RoleID: o.RoleID, RoleName: o.RoleName,
			ConnectionID: b.ConnectionID, ConnectionName: t.ConnectionName,
			AuthMode: t.AuthMode, CredentialFingerprint: fingerprint,
			ToolID: b.ToolID, ToolVersionID: b.ToolVersionID, ToolName: t.Name,
			Policy: t.Policy, Effect: t.Effect, DispatchState: Ready, Revision: 1, Approval: "automatic",
			ArgumentSalt: salt, ArgumentDigest: Digest(salt, args), ArgumentKeys: keys(t.InputSchema, args),
		}
		if v.Policy != "auto" {
			v.Approval = Pending
			v.ExpiresAt = now + 86400
		}
		return v, nil
	}
	return v, mcp.ErrDenied
}

func Binding(v model.Invocation) mcp.Binding {
	return mcp.Binding{ConnectionID: v.ConnectionID, ToolID: v.ToolID, ToolVersionID: v.ToolVersionID}
}

// Check also protects the gap between a human decision and a worker claim.
func Check(tx *gorm.DB, v model.Invocation) error {
	// Serialize the final check with edits to the connection, credentials
	// and tool versions. No network I/O is performed under this lock.
	var row catalog.Connection
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("id").
		Where("id=? AND workspace_id IN ?", v.ConnectionID, []string{v.WorkspaceID, mcp.SystemWorkspaceID}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return mcp.ErrDenied
	}
	if err != nil {
		return err
	}
	b := Binding(v)
	t, err := mcp.Resolve(tx, v.WorkspaceID, v.UserID, b)
	if err != nil {
		return err
	}
	if t.AuthMode != v.AuthMode || t.Name != v.ToolName || t.Policy != v.Policy || t.Effect != v.Effect {
		return mcp.ErrDenied
	}
	current, err := mcp.CredentialFingerprint(tx, v.WorkspaceID, v.UserID, b)
	if err != nil {
		return err
	}
	if current != v.CredentialFingerprint {
		return mcp.ErrDenied
	}
	return nil
}

func eligible(v model.Invocation, operation string, args json.RawMessage) error {
	if v.DispatchState == Dispatching && v.Effect == "write" {
		return ErrUnconfirmed
	}
	if v.DispatchState != Ready && (v.DispatchState != Dispatching || v.OperationID != operation) ||
		operation == "" || v.ArgumentSalt == "" || Digest(v.ArgumentSalt, args) != v.ArgumentDigest || v.ArgumentDigest == "" ||
		!(v.Policy == "auto" && v.Approval == "automatic" || (v.Policy == "confirm" || v.Policy == "admin") && v.Approval == Approved) {
		return mcp.ErrDenied
	}
	return nil
}

// Execute discovers the live catalog outside the transaction. Once the target
// matches, the engine rechecks its lease and we commit the dispatch marker
// immediately before tools/call. Only reads can be sent again on recovery.
func Execute(ctx context.Context, db *gorm.DB, v model.Invocation, operation string, args json.RawMessage, fence func(*gorm.DB) error) (string, error) {
	if err := eligible(v, operation, args); err != nil {
		return "", err
	}
	if fence == nil {
		return "", mcp.ErrDenied
	}
	return mcp.CallGuarded(ctx, db, v.WorkspaceID, v.UserID, Binding(v), args, v.CredentialFingerprint, func() error {
		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := fence(tx); err != nil {
				return err
			}
			if err := Check(tx, v); err != nil {
				return err
			}
			result := tx.Model(&model.Invocation{}).Where("step_id=? AND revision=? AND dispatch_state=?", v.StepID, v.Revision, v.DispatchState).
				Where("engine=? AND run_id=? AND workspace_id=? AND user_id=? AND app_id=?", v.Engine, v.RunID, v.WorkspaceID, v.UserID, v.AppID).
				Where("tool_version_id=? AND credential_fingerprint=? AND approval=? AND argument_digest=?", v.ToolVersionID, v.CredentialFingerprint, v.Approval, v.ArgumentDigest).
				Updates(map[string]any{"dispatch_state": Dispatching, "dispatched_at": time.Now().UTC(), "operation_id": operation, "revision": v.Revision + 1})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return mcp.ErrConflict
			}
			return nil
		})
	})
}
