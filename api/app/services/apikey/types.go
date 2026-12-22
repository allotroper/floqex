// Package apikey grants access to specific operations on published agents.
package apikey

import (
	"errors"
	"time"
)

const (
	ScopeRead        = "agents:read"
	ScopeRun         = "agents:run"
	ScopeRunsRead    = "runs:read"
	ScopeRunsApprove = "runs:approve"
)

var (
	ErrInvalid           = errors.New("api key: invalid request")
	ErrUnauthorized      = errors.New("api key: invalid credential")
	ErrDenied            = errors.New("api key: access denied")
	ErrNotFound          = errors.New("api key: not found")
	ErrConflict          = errors.New("api key: stale revision")
	ErrSecretUnavailable = errors.New("api key: secret not stored")
	ErrSecretStorage     = errors.New("api key: secret storage unavailable")
)

type Input struct {
	Name      string              `json:"name"`
	Scopes    []string            `json:"scopes"`
	AllApps   bool                `json:"all_apps"`
	AppIDs    []string            `json:"app_ids"`
	AppScopes map[string][]string `json:"app_scopes,omitempty"`
	Enabled   *bool               `json:"enabled"`
	Revision  int64               `json:"revision"`
}

type View struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	MaskedKey   string              `json:"masked_key"`
	HasSecret   bool                `json:"has_secret"`
	CanReveal   bool                `json:"can_reveal"`
	Scopes      []string            `json:"scopes"`
	AllApps     bool                `json:"all_apps"`
	AppIDs      []string            `json:"app_ids"`
	AppScopes   map[string][]string `json:"app_scopes,omitempty"`
	Enabled     bool                `json:"enabled"`
	IssuerValid bool                `json:"issuer_valid"`
	Revision    int64               `json:"revision"`
	CreatedAt   time.Time           `json:"created_at"`
	LastUsedAt  *time.Time          `json:"last_used_at"`
}

type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mode string `json:"mode"`
}

type Principal struct {
	KeyID, WorkspaceID, UserID, AppMode string
	// AllApps applies only to catalog access. Run and result authorization
	// bind the principal to the single published app that was verified.
	AllApps bool
	AppIDs  []string
}
