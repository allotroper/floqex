// Package toolruntime stores execution metadata. Arguments and results live
// only in the originating engine's private checkpoints and receipts.
package toolruntime

import "time"

type Invocation struct {
	SkillPath             string `gorm:"size:512"`
	SkillScope            string `gorm:"size:16"`
	Remember              bool   `gorm:"not null;default:false"`
	StepID                string `gorm:"type:int8;primaryKey"`
	RunID                 string `gorm:"type:int8;not null;uniqueIndex:ux_tool_slot"`
	TaskID                string `gorm:"size:96;not null;uniqueIndex:ux_tool_slot"`
	Round                 int    `gorm:"not null;uniqueIndex:ux_tool_slot"`
	Slot                  int    `gorm:"not null;uniqueIndex:ux_tool_slot"`
	Engine                string `gorm:"size:24;not null"`
	WorkspaceID           string `gorm:"type:int8;not null;index:ix_tool_inbox"`
	AppID                 string `gorm:"type:int8;not null"`
	UserID                string `gorm:"type:int8;not null"`
	RoleID                string `gorm:"type:text;not null"`
	RoleName              string `gorm:"size:128;not null"`
	ConnectionName        string `gorm:"size:80;not null"`
	AuthMode              string `gorm:"size:16;not null"`
	ConnectionID          string `gorm:"type:int8;not null"`
	ToolID                string `gorm:"type:int8;not null"`
	ToolVersionID         string `gorm:"type:int8;not null"`
	ToolName              string `gorm:"size:128;not null"`
	CredentialFingerprint string `gorm:"size:64;not null" json:"-"`
	Policy                string `gorm:"size:16;not null"`
	Effect                string `gorm:"size:16;not null"`
	ArgumentSalt          string `gorm:"size:48;not null" json:"-"`
	ArgumentDigest        string `gorm:"size:64;not null"`
	ArgumentKeys          string `gorm:"type:text;not null"`
	OperationID           string `gorm:"size:32"`
	DispatchedAt          *time.Time
	DispatchState         string  `gorm:"size:32;not null"`
	Approval              string  `gorm:"size:24;not null;index:ix_tool_inbox;index:ix_tool_expiry"`
	Revision              int64   `gorm:"not null"`
	ExpiresAt             int64   `gorm:"not null;index:ix_tool_expiry"`
	DecidedBy             *string `gorm:"type:int8;uniqueIndex:ux_tool_decision"`
	CommandID             *string `gorm:"size:128;uniqueIndex:ux_tool_decision"`
	CreatedAt, UpdatedAt  time.Time
}

func (Invocation) TableName() string { return "tool_invocations" }
