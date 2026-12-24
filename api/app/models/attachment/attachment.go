// Package attachment holds private chat input records. Keep tombstones and
// references after disposal so prior messages retain their original order.
package attachment

import "time"

const (
	Writing  = "writing"
	Pending  = "pending"
	Bound    = "bound"
	Deleting = "deleting"
	Deleted  = "deleted"
)

type File struct {
	ID             string  `gorm:"type:int8;primaryKey"`
	FileID         string  `gorm:"size:96;not null;uniqueIndex"`
	WorkspaceID    string  `gorm:"type:int8;not null;index:ix_chat_owner"`
	AppID          string  `gorm:"type:int8;not null;index:ix_chat_owner"`
	Origin         string  `gorm:"size:16;not null;index:ix_chat_owner"`
	ActorKind      string  `gorm:"size:16;not null;index:ix_chat_owner"`
	ActorID        string  `gorm:"type:int8;not null;index:ix_chat_owner"`
	ConversationID *string `gorm:"type:int8;index:ix_chat_owner"`
	Kind           string  `gorm:"size:16;not null"`
	Name           string  `gorm:"size:255;not null;default:''"`
	TextBytes      int     `gorm:"not null;default:0"`
	MimeType       string  `gorm:"size:64;not null"`
	SizeBytes      int64   `gorm:"not null"`
	Width          int     `gorm:"not null"`
	Height         int     `gorm:"not null"`
	// SHA256 covers the complete stored object, including extracted document
	// text. ContentSHA256 covers only the original bytes sent by the user.
	SHA256         string `gorm:"size:64;not null" json:"-"`
	ContentSHA256  string `gorm:"column:content_sha256;size:64;not null;default:'';index:ix_chat_content" json:"-"`
	ObjectKey      string `gorm:"size:160;not null;index:ix_chat_object" json:"-"`
	Status         string `gorm:"size:16;not null;index:ix_chat_expiry"`
	CreatedAt      time.Time
	BoundAt        *time.Time
	ExpiresAt      time.Time `gorm:"not null;index:ix_chat_expiry"`
	DeletedAt      *time.Time
	RetryAt        *time.Time `gorm:"index"`
	DeleteAttempts int        `gorm:"not null;default:0"`
}

func (File) TableName() string { return "chat_attachments" }

type Ref struct {
	ID           string  `gorm:"type:int8;primaryKey"`
	AttachmentID string  `gorm:"type:int8;not null;index:ix_chat_usage"`
	Origin       string  `gorm:"size:16;not null;uniqueIndex:ux_chat_input"`
	RunKind      string  `gorm:"size:16;not null;uniqueIndex:ux_chat_input"`
	RunID        string  `gorm:"size:36;not null;uniqueIndex:ux_chat_input"`
	TaskID       string  `gorm:"size:128;not null;uniqueIndex:ux_chat_input"`
	RoleID       string  `gorm:"size:128;not null"`
	Source       string  `gorm:"size:40;not null;uniqueIndex:ux_chat_input"`
	Ordinal      int     `gorm:"not null;uniqueIndex:ux_chat_input"`
	MessageID    *string `gorm:"type:int8;index"`
	ParentRefID  *string `gorm:"type:int8"`
	VersionID    string  `gorm:"size:96;not null"`
	Active       bool    `gorm:"not null;index:ix_chat_usage"`
	LeaseOwner   string  `gorm:"size:64;not null"`
	LeaseEpoch   int64   `gorm:"not null"`
	LeaseUntil   *time.Time
	CreatedAt    time.Time
}

func (Ref) TableName() string { return "chat_attachment_refs" }

// Import stores no URL, header, query string, or remote response. Resolved
// contains only opaque IDs, including partial progress across retries.
type Import struct {
	ID          string    `gorm:"type:int8;primaryKey"`
	WorkspaceID string    `gorm:"type:int8;not null;uniqueIndex:ux_chat_import"`
	AppID       string    `gorm:"type:int8;not null;uniqueIndex:ux_chat_import"`
	Origin      string    `gorm:"size:16;not null;uniqueIndex:ux_chat_import"`
	ActorID     string    `gorm:"type:int8;not null;uniqueIndex:ux_chat_import"`
	RequestID   string    `gorm:"size:128;not null;uniqueIndex:ux_chat_import"`
	Digest      string    `gorm:"size:64;not null"`
	LeaseEpoch  int64     `gorm:"not null"`
	LeaseUntil  time.Time `gorm:"not null;index"`
	Status      string    `gorm:"size:16;not null"`
	Resolved    string    `gorm:"type:text;not null" json:"-"`
	CreatedAt   time.Time
}

func (Import) TableName() string { return "chat_attachment_imports" }
