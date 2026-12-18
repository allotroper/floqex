package harness

// Persistent grants are immutable. A replacement receives a fresh ID so active
// runs and remembered script approvals cannot silently inherit new privileges.
type SkillGrant struct {
	ID          string `gorm:"type:int8;primaryKey" json:"id"`
	WorkspaceID string `gorm:"type:int8;not null;uniqueIndex:ux_skill_grant" json:"-"`
	AppID       string `gorm:"type:int8;not null;uniqueIndex:ux_skill_grant" json:"-"`
	UserID      string `gorm:"type:int8;not null;uniqueIndex:ux_skill_grant" json:"-"`
	SkillID     string `gorm:"type:int8;not null;uniqueIndex:ux_skill_grant" json:"skill_id"`
	VersionID   string `gorm:"type:int8;not null" json:"version_id"`
	Scope       string `gorm:"size:16;not null;uniqueIndex:ux_skill_grant" json:"scope"`
	Target      string `gorm:"type:int8;not null;uniqueIndex:ux_skill_grant" json:"target"`
}

func (SkillGrant) TableName() string { return "harness_skill_grants" }

type ScriptGrant struct {
	ID          string `gorm:"size:64;primaryKey"`
	WorkspaceID string `gorm:"type:int8;not null;index:ix_personal_script"`
	UserID      string `gorm:"type:int8;not null;index:ix_personal_script"`
	SkillID     string `gorm:"type:int8;not null;index:ix_personal_script"`
	GrantID     string `gorm:"type:int8;not null;index"`
}

func (ScriptGrant) TableName() string { return "harness_script_grants" }
