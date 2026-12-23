// Package mcp resolves reviewed workspace tools to server-owned connections.
package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
)

// SystemWorkspaceID is reserved for platform-owned connections. A real
// workspace and user must both have positive IDs to invoke any tool.
const SystemWorkspaceID = "0"

var (
	ErrDenied             = errors.New("mcp: access denied")
	ErrInvalid            = errors.New("mcp: invalid request")
	ErrConflict           = errors.New("mcp: stale revision")
	ErrCredentialRequired = errors.New("mcp: personal credential required")
	ErrAuthConfig         = fmt.Errorf("%w: invalid authentication settings", ErrInvalid)
	ErrDisabled           = errors.New("mcp: configuration unavailable")
	ErrCredentialStorage  = fmt.Errorf("%w: credential encryption unavailable", ErrDisabled)
	ErrAllowlistEmpty     = fmt.Errorf("%w: no allowed hosts configured", ErrDisabled)
	ErrHostNotAllowed     = fmt.Errorf("%w: host not on allowlist", ErrInvalid)
	ErrUnavailable        = errors.New("mcp: tool discovery unavailable")
	ErrUpstream           = errors.New("mcp: service failed")
)

type Binding struct {
	ConnectionID  string `json:"connection_id"`
	ToolID        string `json:"tool_id"`
	ToolVersionID string `json:"tool_version_id"`
	FollowLatest  bool   `json:"follow_latest,omitempty"`
}

// Latest keeps the reviewed tool identity. Only role configuration and new
// model turns follow changes. An invocation must retain its exact binding.
func (b Binding) Latest() Binding {
	return Binding{ConnectionID: b.ConnectionID, ToolID: b.ToolID, FollowLatest: true}
}

type Resolved struct {
	Binding                           Binding
	Name, Description, Policy, Effect string
	ConnectionName, AuthMode          string
	InputSchema                       json.RawMessage
}

type Catalog struct {
	CanManage   bool         `json:"can_manage"`
	Connections []Connection `json:"connections"`
}

type Connection struct {
	ID                   string `json:"id"`
	WorkspaceID          string `json:"workspace_id,omitempty"`
	Scope                string `json:"scope"`
	Name                 string `json:"name"`
	Endpoint             string `json:"endpoint"`
	AuthMode             string `json:"auth_mode"`
	AuthType             string `json:"auth_type"`
	APIKeyHeader         string `json:"api_key_header"`
	Enabled              bool   `json:"enabled"`
	Revision             int64  `json:"revision"`
	CredentialConfigured bool   `json:"credential_configured"`
	Tools                []Tool `json:"tools"`
}

type Tool struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	VersionID   string          `json:"version_id"`
	InputSchema json.RawMessage `json:"input_schema"`
	Policy      string          `json:"policy"`
	Effect      string          `json:"effect"`
	Enabled     bool            `json:"enabled"`
}

type ConnectionInput struct {
	Name         string  `json:"name"`
	Endpoint     string  `json:"endpoint"`
	AuthMode     string  `json:"auth_mode"`
	AuthType     *string `json:"auth_type,omitempty"`
	APIKeyHeader *string `json:"api_key_header,omitempty"`
	Enabled      *bool   `json:"enabled"`
	Token        *string `json:"token,omitempty"`
	Revision     int64   `json:"revision,omitempty"`
}

type SyncInput struct {
	Revision    int64  `json:"revision"`
	PreviewID   string `json:"preview_id"`
	EnableAdded bool   `json:"enable_added,omitempty"`
}

type ReviewInput struct {
	Enabled  *bool  `json:"enabled"`
	Policy   string `json:"policy"`
	Effect   string `json:"effect"`
	Revision int64  `json:"revision"`
}
