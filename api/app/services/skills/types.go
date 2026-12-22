// Package skills manages authored documents. A binding carries no code, file
// contents, credentials or grants and must be resolved for the acting user.
package skills

import "errors"

var (
	ErrInvalid  = errors.New("skills: invalid request")
	ErrDenied   = errors.New("skills: unavailable or access denied")
	ErrConflict = errors.New("skills: stale revision")
)

type Binding struct {
	SkillID      string `json:"skill_id"`
	VersionID    string `json:"version_id"`
	FollowLatest bool   `json:"follow_latest,omitempty"`
	Mode         string `json:"mode"`
}

type Resolved struct {
	Binding                 Binding
	Scope                   string
	Name, Description, Body string
	Files                   map[string]string
	RequiredToolIDs         []string
}

const (
	Personal  = "personal"
	Workspace = "workspace"
	Builtin   = "builtin"
	OnDemand  = "on_demand"
	Always    = "always"
)

type Catalog struct {
	CanManage bool    `json:"can_manage"`
	Skills    []Skill `json:"skills"`
}

type Skill struct {
	ID              string   `json:"id"`
	WorkspaceID     string   `json:"workspace_id,omitempty"`
	Scope           string   `json:"scope"`
	Source          string   `json:"source"`
	Revision        int64    `json:"revision"`
	Enabled         bool     `json:"enabled"`
	VersionID       string   `json:"version_id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	HasDraft        bool     `json:"has_draft"`
	RequiredToolIDs []string `json:"required_tool_ids,omitempty"`
}

type Content struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Body            string            `json:"body"`
	Files           map[string]string `json:"files"`
	RequiredToolIDs []string          `json:"required_tool_ids,omitempty"`
}

type Detail struct {
	Skill     Skill    `json:"skill"`
	Draft     *Content `json:"draft,omitempty"`
	Published *Content `json:"published,omitempty"`
}
