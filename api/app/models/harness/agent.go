package harness

import "time"

const (
	OriginDebug = "debug"
	OriginPlaza = "plaza"
	OriginAPI   = "api" // Scope.UserID identifies the API key for these runs.
)

// AgentSession is private to the scheduler. Only a redacted projection of the
// state is returned to the run owner. No model credentials belong here.
type AgentSession struct {
	RunID          string  `gorm:"type:int8;primaryKey"`
	VersionID      string  `gorm:"size:96;not null"`
	ReleaseID      *string `gorm:"type:int8"`
	ConversationID *string `gorm:"type:int8;index"`
	Query          string  `gorm:"type:text;not null"`
	Answer         string  `gorm:"type:text;not null"`
	State          string  `gorm:"type:text;not null"`
}

func (AgentSession) TableName() string { return "harness_sessions" }

type Command struct {
	RunID            string `gorm:"type:int8;primaryKey"`
	CommandID        string `gorm:"size:128;primaryKey"`
	ExpectedRevision int64  `gorm:"not null"`
	Action           string `gorm:"size:32;not null"`
	CreatedAt        time.Time
}

func (Command) TableName() string { return "harness_commands" }
