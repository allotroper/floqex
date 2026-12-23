package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	model "github.com/allotroper/floqex/api/app/models/mcp"
	member "github.com/allotroper/floqex/api/app/models/workspace_has_user"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Client is injected by the server, never selected by a tool or request body.
type Client interface {
	ValidateEndpoint(string) error
	ListTools(context.Context, string, string) ([]mcpclient.Tool, error)
	CallTool(context.Context, string, string, string, json.RawMessage) (string, error)
	Seal(string, string) (string, error)
	Open(string, string) (string, error)
}

type clientKey struct{}

func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

func client(ctx context.Context) Client {
	if c, ok := ctx.Value(clientKey{}).(Client); ok {
		return c
	}
	return mcpclient.New()
}

func validID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func access(db *gorm.DB, workspaceID, userID string) (bool, error) {
	if isAdmin(db) || !validID(workspaceID) || !validID(userID) {
		return false, ErrDenied
	}
	var roles []string
	err := db.Table("workspace_has_users AS m").
		Joins("JOIN users AS u ON u.id=m.user_id").
		Where("m.workspace_id=? AND m.user_id=? AND u.disabled_at IS NULL AND u.must_change_password=?", workspaceID, userID, false).
		Pluck("m.role", &roles).Error
	if err != nil {
		return false, err
	}
	if len(roles) != 1 {
		return false, ErrDenied
	}
	switch roles[0] {
	case member.RoleAdmin, member.RoleOwner:
		return true, nil
	case member.RoleMember:
		return false, nil
	default:
		return false, ErrDenied
	}
}

func validPolicy(policy, effect string) bool {
	return (policy == "auto" || policy == "confirm" || policy == "admin" || policy == "deny") && (effect == "read" || effect == "write")
}

func validToken(s string) bool {
	if len(s) > 4096 {
		return false
	}
	for i := range len(s) {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// Every encrypted field is bound to its destination and principal. Moving a
// ciphertext to another row or header must never make it usable there.
func aad(c model.Connection, userID string) string {
	fields := []string{"mcp.v1.bearer", c.WorkspaceID, c.ID, strconv.FormatInt(c.Generation, 10), c.AuthMode, userID, c.Endpoint}
	if c.APIKeyHeader != "" {
		fields[0] = "mcp.v1.api_key"
		fields = append(fields, c.APIKeyHeader)
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

func seal(cl Client, c model.Connection, userID, token string) (string, error) {
	if !validToken(token) {
		return "", ErrInvalid
	}
	if token == "" {
		return "", nil
	}
	sealed, err := cl.Seal(token, aad(c, userID))
	if err != nil || sealed == "" {
		return "", ErrCredentialStorage
	}
	return sealed, nil
}

func personal(db *gorm.DB, c model.Connection, userID string) *gorm.DB {
	return db.Model(&model.Credential{}).Where("workspace_id=? AND connection_id=? AND user_id=?", c.WorkspaceID, c.ID, userID)
}

type credential struct {
	token       string
	fingerprint string
}

func credentialFor(db *gorm.DB, cl Client, c model.Connection, workspaceID, userID string) (credential, error) {
	secret := c.ServiceToken
	switch c.AuthMode {
	case "personal":
		// Bind personal tokens to the actual calling workspace both in SQL
		// and in authenticated encryption. Only admin discovery uses scope 0.
		c.WorkspaceID = workspaceID
		var p model.Credential
		err := personal(db, c, userID).Take(&p).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && p.Token == "") {
			return credential{}, ErrCredentialRequired
		}
		if err != nil {
			return credential{}, err
		}
		secret = p.Token
	case "service":
		if c.APIKeyHeader != "" && secret == "" {
			return credential{}, ErrDisabled
		}
		userID = ""
	default:
		return credential{}, ErrDenied
	}
	var token string
	if secret != "" {
		var err error
		token, err = cl.Open(secret, aad(c, userID))
		if err != nil || token == "" || !validToken(token) {
			return credential{}, ErrDisabled
		}
	}
	// Hash the randomized ciphertext, never the low-entropy plaintext.
	sum := sha256.Sum256([]byte(aad(c, userID) + "\x00" + secret))
	return credential{token: token, fingerprint: hex.EncodeToString(sum[:])}, nil
}

type target struct {
	Resolved
	connection model.Connection
}

func resolve(db *gorm.DB, workspaceID, userID string, b Binding) (target, error) {
	if _, err := access(db, workspaceID, userID); err != nil {
		return target{}, err
	}
	return resolveFrom(db, []string{workspaceID, SystemWorkspaceID}, b)
}

// ResolveSystem validates dependencies when publishing a system skill. It
// cannot return a workspace tool, connection secrets or execution authority.
func ResolveSystem(db *gorm.DB, b Binding) (Resolved, error) {
	t, err := resolveFrom(db, []string{SystemWorkspaceID}, b)
	return t.Resolved, err
}

// ResolveWorkspaceTools checks a dependency for the site administrator editing
// a workspace skill. Execution still requires a member and their own credential.
func ResolveWorkspaceTools(db *gorm.DB, workspaceID string, b Binding) (Resolved, error) {
	if !validID(workspaceID) {
		return Resolved{}, ErrDenied
	}
	t, err := resolveFrom(db, []string{workspaceID, SystemWorkspaceID}, b)
	return t.Resolved, err
}

func resolveFrom(db *gorm.DB, workspaceIDs []string, b Binding) (target, error) {
	if !validID(b.ConnectionID) || !validID(b.ToolID) || b.FollowLatest != (b.ToolVersionID == "") || (!b.FollowLatest && !validID(b.ToolVersionID)) {
		return target{}, ErrDenied
	}
	var row struct {
		model.Connection                                              `gorm:"embedded"`
		ToolName, VersionID, Description, InputSchema, Policy, Effect string
	}
	err := db.Table("mcp_connections AS c").
		Select("c.*, t.name AS tool_name, t.version_id, v.description, v.input_schema, v.policy, v.effect").
		Joins("JOIN mcp_tools AS t ON t.connection_id=c.id AND t.generation=c.generation AND t.present=?", true).
		Joins("JOIN mcp_tool_versions AS v ON v.id=t.version_id AND v.tool_id=t.id AND v.enabled=?", true).
		Where("c.workspace_id IN ? AND c.id=? AND t.id=? AND c.enabled=?", workspaceIDs, b.ConnectionID, b.ToolID, true).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return target{}, ErrDenied
	}
	if err != nil {
		return target{}, err
	}
	if (!b.FollowLatest && row.VersionID != b.ToolVersionID) || row.Policy == "deny" || !validPolicy(row.Policy, row.Effect) ||
		(row.AuthMode != "service" && row.AuthMode != "personal") || toolargs.Check(json.RawMessage(row.InputSchema)) != nil {
		return target{}, ErrDenied
	}
	b.ToolVersionID, b.FollowLatest = row.VersionID, false
	return target{Resolved: Resolved{Binding: b, ConnectionName: row.Connection.Name, AuthMode: row.AuthMode, Name: row.ToolName, Description: row.Description, Policy: row.Policy, Effect: row.Effect, InputSchema: json.RawMessage(row.InputSchema)}, connection: row.Connection}, nil
}

// Resolve freezes a reviewed tool without requiring the publisher to have a
// personal credential. Callers must recheck the frozen version before execution.
func Resolve(db *gorm.DB, workspaceID, userID string, b Binding) (Resolved, error) {
	t, err := resolve(db, workspaceID, userID, b)
	return t.Resolved, err
}

func CheckCredential(db *gorm.DB, workspaceID, userID string, b Binding) error {
	_, err := CredentialFingerprint(db, workspaceID, userID, b)
	return err
}

func CredentialFingerprint(db *gorm.DB, workspaceID, userID string, b Binding) (string, error) {
	t, err := resolve(db, workspaceID, userID, b)
	if err != nil {
		return "", err
	}
	// In the dispatch transaction, serialize the final authorization with
	// policy edits. No network request runs under this lock.
	cl, err := connectionClient(db.Clauses(clause.Locking{Strength: "SHARE"}), t.connection)
	if err != nil {
		return "", ErrDisabled
	}
	cred, err := credentialFor(db, cl, t.connection, workspaceID, userID)
	return cred.fingerprint, err
}

// CallGuarded requires a frozen version, the original caller credential and
// a durable dispatch reservation. The guard runs after discovery and before
// any tool arguments leave the process. A failed guard is returned unchanged.
func CallGuarded(ctx context.Context, db *gorm.DB, workspaceID, userID string, b Binding, args json.RawMessage, expectedFingerprint string, guard func() error) (string, error) {
	if b.FollowLatest || !validID(b.ToolVersionID) || guard == nil || expectedFingerprint == "" {
		return "", ErrDenied
	}
	db = db.WithContext(ctx)
	t, err := resolve(db, workspaceID, userID, b)
	if err != nil {
		return "", err
	}
	if toolargs.Validate(t.InputSchema, args) != nil {
		return "", ErrInvalid
	}
	cl, err := connectionClient(db, t.connection)
	if err != nil {
		return "", ErrDisabled
	}
	cred, err := credentialFor(db, cl, t.connection, workspaceID, userID)
	if err != nil {
		return "", err
	}
	if cred.fingerprint != expectedFingerprint {
		return "", ErrDenied
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Discovery is per caller. A workspace manager may see a different tool
	// with the same name, or the remote schema may have changed since review.
	// Recheck local revocation after that network trip and before sending args.
	var guardErr error
	verified := false
	beforeCall := func(live []mcpclient.Tool) error {
		items, err := definitions(live)
		if err != nil {
			return err
		}
		approved := toolRow{Name: t.Name, Description: t.Description, InputSchema: string(t.InputSchema)}
		for _, item := range items {
			if !approved.matches(item) {
				continue
			}
			fingerprint, err := CredentialFingerprint(db, workspaceID, userID, b)
			if err != nil {
				return err
			}
			if fingerprint != cred.fingerprint {
				return ErrDenied
			}
			if guardErr = guard(); guardErr != nil {
				return guardErr
			}
			verified = true
			return nil
		}
		return ErrDenied
	}
	var result string
	if transport, ok := cl.(*mcpclient.Client); ok {
		result, err = transport.CallToolChecked(ctx, t.connection.Endpoint, cred.token, t.Name, args, beforeCall)
	} else {
		var live []mcpclient.Tool
		live, err = cl.ListTools(ctx, t.connection.Endpoint, cred.token)
		if err == nil {
			err = beforeCall(live)
		}
		if err == nil {
			result, err = cl.CallTool(ctx, t.connection.Endpoint, cred.token, t.Name, args)
		}
	}
	if guardErr != nil {
		return "", guardErr
	}
	if !verified {
		if errors.Is(err, ErrDenied) || errors.Is(err, ErrCredentialRequired) || errors.Is(err, ErrDisabled) {
			return "", err
		}
		return "", callFailure(ErrUnavailable, err)
	}
	if err != nil || (cred.token != "" && strings.Contains(result, cred.token)) {
		return "", callFailure(ErrUpstream, err)
	}
	return result, nil
}

// Preserve the existing classification (especially for uncertain writes).
// Never propagate arbitrary network, credential or client errors.
func callFailure(kind, err error) error {
	if _, ok := mcpclient.ServerResponse(err); ok {
		return errors.Join(kind, err)
	}
	return kind
}
