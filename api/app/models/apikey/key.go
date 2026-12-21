// Package apikey stores workspace credentials. Only the digest is used for lookup.
package apikey

import "time"

type Key struct {
	ID               string              `gorm:"type:int8;primaryKey"`
	WorkspaceID      string              `gorm:"type:int8;not null;index"`
	IssuerID         string              `gorm:"type:int8;not null"`
	MembershipID     string              `gorm:"type:int8;not null"`
	SessionVersion   int64               `gorm:"not null"`
	Digest           string              `gorm:"size:64;not null;uniqueIndex:ux_api_keys_digest" json:"-"`
	SecretCiphertext string              `gorm:"type:text" json:"-"`
	MaskedKey        string              `gorm:"size:32;not null"`
	Name             string              `gorm:"size:64;not null"`
	Scopes           []string            `gorm:"type:text;serializer:json;not null"`
	AllApps          bool                `gorm:"not null;default:false"`
	AppIDs           []string            `gorm:"type:text;serializer:json;not null"`
	AppScopes        map[string][]string `gorm:"type:text;serializer:json"`
	Enabled          bool                `gorm:"not null"`
	Revision         int64               `gorm:"not null"`
	CreatedAt        time.Time
	LastUsedAt       *time.Time
}

func (Key) TableName() string { return "api_keys" }
