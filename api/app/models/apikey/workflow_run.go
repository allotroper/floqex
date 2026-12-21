package apikey

import "time"

// WorkflowRun is a durable submission for one API key and one immutable
// published version. Clear the request payload once processing has ended.
type WorkflowRun struct {
	ID             string     `gorm:"type:int8;primaryKey"`
	WorkspaceID    string     `gorm:"type:int8;not null"`
	AppID          string     `gorm:"type:int8;not null"`
	KeyID          string     `gorm:"type:int8;not null"`
	VersionID      string     `gorm:"type:int8;not null"`
	ConversationID string     `gorm:"type:int8;not null"`
	Payload        string     `gorm:"type:text;not null" json:"-"`
	Status         string     `gorm:"size:16;not null;index:idx_api_run_pending"`
	StartedAt      *time.Time `gorm:"index:idx_api_run_pending"`
	Answer         string     `gorm:"type:text" json:"-"`
	ErrorCode      string     `gorm:"size:32"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (WorkflowRun) TableName() string { return "api_workflow_runs" }
