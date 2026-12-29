package file_policy

import "time"

const (
	System     = "system"
	MaxFileMB  = 100
	MinChunkMB = 5
	MaxChunkMB = 20

	DefaultChatFileCount = 4
	MaxChatFileCount     = 20
)

// All persisted settings are whole MiB. A smaller file is a single final part.
type Limits struct {
	MaxFileSizeMB int `gorm:"column:max_file_size_mb;not null" json:"max_file_size_mb"`
	ChunkSizeMB   int `gorm:"column:chunk_size_mb;not null" json:"chunk_size_mb"`
}

func (l Limits) Valid() bool {
	return l.MaxFileSizeMB >= 1 && l.MaxFileSizeMB <= MaxFileMB &&
		l.ChunkSizeMB >= MinChunkMB && l.ChunkSizeMB <= MaxChunkMB
}

type Policy struct {
	Scope    string `gorm:"primaryKey;size:64" json:"-"`
	Revision int64  `gorm:"not null" json:"revision"`
	Inherit  bool   `gorm:"not null" json:"inherit"`
	Limits
	// NULL keeps the pre-existing environment defaults until an administrator
	// explicitly saves the switch or its workspace scope.
	ChatImagesEnabled      *bool     `json:"-"`
	ChatImagesWorkspaces   string    `gorm:"type:text;not null;default:''" json:"-"`
	ChatFileMaxMB          int       `gorm:"column:chat_file_max_mb;not null;default:20" json:"-"`
	ChatFileTotalMB        int       `gorm:"column:chat_file_total_mb;not null;default:50" json:"-"`
	ChatFileCount          int       `gorm:"column:chat_file_count;not null;default:4" json:"-"`
	ChatImageRetentionDays int       `gorm:"not null;default:30" json:"chat_image_retention_days"`
	UpdatedAt              time.Time `json:"-"`
}

func (Policy) TableName() string { return "file_upload_policies" }

func Default() Policy {
	return Policy{Scope: System, Revision: 1, ChatImageRetentionDays: 30, ChatFileMaxMB: 20, ChatFileTotalMB: 50, ChatFileCount: DefaultChatFileCount, Limits: Limits{MaxFileSizeMB: 20, ChunkSizeMB: 5}}
}
