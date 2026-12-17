package harnessconfig

import "time"

type Draft struct {
	AppID                string `gorm:"type:int8;primaryKey"`
	WorkspaceID          string `gorm:"type:int8;not null"`
	Revision             int64  `gorm:"not null"`
	Config               string `gorm:"type:text;not null" json:"-"`
	CreatedAt, UpdatedAt time.Time
}

func (Draft) TableName() string { return "harness_drafts" }
