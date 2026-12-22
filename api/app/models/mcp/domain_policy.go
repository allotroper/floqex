package mcp

import "time"

// DomainPolicy is shared by the platform catalog and all workspaces.
// Hosts contains comma-separated DNS names, never URLs or credentials.
type DomainPolicy struct {
	ID        int    `gorm:"primaryKey;autoIncrement:false"`
	Mode      string `gorm:"size:16;not null"`
	Hosts     string `gorm:"type:text;not null"`
	Revision  int64  `gorm:"not null"`
	UpdatedAt time.Time
}

func (DomainPolicy) TableName() string { return "mcp_domain_policies" }
