// Package harness contains the durable records of the agent scheduler.
package harness

import "time"

type Scope struct {
	WorkspaceID string `gorm:"type:int8;not null;uniqueIndex:ux_harness_submission"`
	UserID      string `gorm:"type:int8;not null;uniqueIndex:ux_harness_submission"`
	AppID       string `gorm:"type:int8;not null;uniqueIndex:ux_harness_submission"`
}

type Run struct {
	ID                   string `gorm:"type:int8;primaryKey"`
	Scope                `gorm:"embedded"`
	Origin               string `gorm:"size:16;not null;default:''"`
	RequestID            string `gorm:"size:128;not null;uniqueIndex:ux_harness_submission"`
	Digest               string `gorm:"size:64;not null"`
	Status               string `gorm:"size:32;not null"`
	ErrorCode            string `gorm:"size:48"`
	Revision             int64  `gorm:"not null"`
	CreatedAt, UpdatedAt time.Time
}

func (Run) TableName() string { return "harness_runs" }

// Times used for leasing are Unix milliseconds read from the database clock.
type Step struct {
	ID             string `gorm:"type:int8;primaryKey"`
	RunID          string `gorm:"type:int8;not null;uniqueIndex:ux_harness_step"`
	Position       int    `gorm:"not null;uniqueIndex:ux_harness_step"`
	Kind           string `gorm:"size:64;not null"`
	Effect         string `gorm:"size:16;not null"`
	Input          string `gorm:"type:text;not null"`
	Assignment     string `gorm:"type:text" json:"-"`
	PublicText     string `gorm:"type:text" json:"-"`
	PublicThinking string `gorm:"type:text" json:"-"`
	Status         string `gorm:"size:32;not null;index:ix_harness_ready"`
	LeaseUntil     int64  `gorm:"not null;index:ix_harness_ready"`
	LeaseEpoch     int64  `gorm:"not null"`
	LeaseOwner     string `gorm:"size:128"`
}

func (Step) TableName() string { return "harness_steps" }

type Attempt struct {
	StepID               string `gorm:"type:int8;primaryKey"`
	Epoch                int64  `gorm:"primaryKey;autoIncrement:false"`
	Owner                string `gorm:"size:128;not null"`
	Status               string `gorm:"size:32;not null"`
	CreatedAt, UpdatedAt time.Time
}

func (Attempt) TableName() string { return "harness_attempts" }

// One external operation per step, irrespective of the number of attempts.
type Operation struct {
	ID                   string `gorm:"type:int8;primaryKey"`
	StepID               string `gorm:"type:int8;not null;uniqueIndex"`
	Status               string `gorm:"size:32;not null"`
	Receipt              string `gorm:"type:text"`
	CreatedAt, UpdatedAt time.Time
}

func (Operation) TableName() string { return "harness_operations" }

type Checkpoint struct {
	RunID         string `gorm:"type:int8;primaryKey"`
	Revision      int64  `gorm:"primaryKey;autoIncrement:false"`
	SchemaVersion int    `gorm:"not null"`
	StepID        string `gorm:"type:int8;not null;uniqueIndex"`
	OperationID   string `gorm:"type:int8;not null"`
	CreatedAt     time.Time
}

func (Checkpoint) TableName() string { return "harness_checkpoints" }

type Event struct {
	RunID     string `gorm:"type:int8;primaryKey"`
	Seq       int64  `gorm:"primaryKey;autoIncrement:false"`
	StepID    string `gorm:"type:int8;not null"`
	Type      string `gorm:"size:64;not null"`
	ErrorCode string `gorm:"size:48"`
	Status    string `gorm:"size:32;not null"`
	CreatedAt time.Time
}

func (Event) TableName() string { return "harness_events" }

type Outbox struct {
	ID        string     `gorm:"type:int8;primaryKey"`
	RunID     string     `gorm:"type:int8;not null"`
	StepID    string     `gorm:"type:int8;not null;uniqueIndex"`
	SentAt    *time.Time `gorm:"index:ix_harness_dispatch"`
	CreatedAt time.Time  `gorm:"index:ix_harness_dispatch"`
}

func (Outbox) TableName() string { return "harness_outbox" }
