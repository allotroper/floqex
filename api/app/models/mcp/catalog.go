// Package mcp persists the workspace catalog. Credentials never belong in a
// tool version, a published application, or an execution snapshot.
package mcp

import "time"

type Connection struct {
	ID                   string `gorm:"type:int8;primaryKey"`
	WorkspaceID          string `gorm:"type:int8;not null;index"`
	Name                 string `gorm:"size:80;not null"`
	Endpoint             string `gorm:"type:text;not null"`
	AuthMode             string `gorm:"size:16;not null"`
	APIKeyHeader         string `gorm:"column:api_key_header;size:64;not null;default:''"`
	ServiceToken         string `gorm:"type:text;not null" json:"-"`
	Enabled              bool   `gorm:"not null"`
	Generation           int64  `gorm:"not null"`
	Revision             int64  `gorm:"not null"`
	CreatedAt, UpdatedAt time.Time
}

func (Connection) TableName() string { return "mcp_connections" }

type Credential struct {
	WorkspaceID  string `gorm:"type:int8;primaryKey;autoIncrement:false"`
	ConnectionID string `gorm:"type:int8;primaryKey;autoIncrement:false"`
	UserID       string `gorm:"type:int8;primaryKey;autoIncrement:false"`
	Token        string `gorm:"type:text;not null" json:"-"`
	UpdatedAt    time.Time
}

func (Credential) TableName() string { return "mcp_credentials" }

// A tool keeps its identity across discovery. Only the currently reviewed
// version can be called. A missing tool must be reviewed on reappearance.
type Tool struct {
	ID           string `gorm:"type:int8;primaryKey"`
	ConnectionID string `gorm:"type:int8;not null;uniqueIndex:ux_mcp_tool"`
	Generation   int64  `gorm:"not null;uniqueIndex:ux_mcp_tool"`
	Name         string `gorm:"size:128;not null;uniqueIndex:ux_mcp_tool"`
	VersionID    string `gorm:"type:int8;not null"`
	Present      bool   `gorm:"not null"`
}

func (Tool) TableName() string { return "mcp_tools" }

type ToolVersion struct {
	ID          string `gorm:"type:int8;primaryKey"`
	ToolID      string `gorm:"type:int8;not null;index"`
	Description string `gorm:"type:text;not null"`
	InputSchema string `gorm:"type:text;not null"`
	Policy      string `gorm:"size:16;not null"`
	Effect      string `gorm:"size:16;not null"`
	Enabled     bool   `gorm:"not null"`
	CreatedAt   time.Time
}

func (ToolVersion) TableName() string { return "mcp_tool_versions" }
