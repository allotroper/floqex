// Package skills stores private drafts separately from immutable releases.
package skills

import "time"

// Name and description are available without loading bodies or attached files.
type Document struct {
	Name            string `gorm:"size:80;not null"`
	Description     string `gorm:"size:512;not null"`
	Body            string `gorm:"type:text;not null" json:"-"`
	Files           string `gorm:"type:text;not null" json:"-"`
	RequiredToolIDs string `gorm:"type:text;not null" json:"-"`
}

type Skill struct {
	ID                   string   `gorm:"type:int8;primaryKey"`
	WorkspaceID          string   `gorm:"type:int8;not null;index:ix_skills_workspace"`
	OwnerID              string   `gorm:"type:int8;not null;index:ix_skills_workspace"`
	Scope                string   `gorm:"size:16;not null"`
	Source               string   `gorm:"size:16;not null"`
	Revision             int64    `gorm:"not null"`
	Enabled              bool     `gorm:"not null"`
	Archived             bool     `gorm:"not null"`
	VersionID            *string  `gorm:"type:int8"`
	Draft                Document `gorm:"embedded;embeddedPrefix:draft_" json:"-"`
	CreatedAt, UpdatedAt time.Time
}

func (Skill) TableName() string { return "skills" }

type Version struct {
	ID              string `gorm:"type:int8;primaryKey"`
	SkillID         string `gorm:"type:int8;not null;index"`
	Name            string `gorm:"size:80;not null"`
	Description     string `gorm:"size:512;not null"`
	FileNames       string `gorm:"type:text;not null" json:"-"`
	RequiredToolIDs string `gorm:"type:text;not null" json:"-"`
	// Only the original bundled releases are imported before object storage is available.
	SeedContent *string `gorm:"type:text" json:"-"`
	SHA256      string  `gorm:"size:64;not null" json:"-"`
	Size        int64   `gorm:"not null"`
	CreatedAt   time.Time
}

func (Version) TableName() string { return "skill_versions" }
