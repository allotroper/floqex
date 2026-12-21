package apikey

import "time"

// WorkflowRequest only exists for calls with an explicit idempotency key.
// Async entries point at the queue's run. Only inline executions store their
// outcome here, and only the final public answer may be replayed.
type WorkflowRequest struct {
	RunID          string  `gorm:"size:36;primaryKey"`
	WorkspaceID    string  `gorm:"type:int8;not null;uniqueIndex:ux_api_workflow_request"`
	KeyID          string  `gorm:"type:int8;not null;uniqueIndex:ux_api_workflow_request"`
	AppID          string  `gorm:"type:int8;not null;uniqueIndex:ux_api_workflow_request"`
	RequestID      string  `gorm:"size:128;not null;uniqueIndex:ux_api_workflow_request" json:"-"`
	Digest         string  `gorm:"size:64;not null" json:"-"`
	VersionID      *string `gorm:"type:int8"`
	ConversationID string  `gorm:"type:int8;not null"`
	Stream         bool    `gorm:"not null"`
	Async          bool    `gorm:"not null"`
	Status         string  `gorm:"size:16"`
	Answer         string  `gorm:"type:text" json:"-"`
	CreatedAt      time.Time
}

func (WorkflowRequest) TableName() string { return "api_workflow_requests" }
