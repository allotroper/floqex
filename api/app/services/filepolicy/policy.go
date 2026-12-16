// Package filepolicy resolves the global upload limit and per-workspace overrides.
package filepolicy

import (
	"errors"
	"fmt"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/services/files"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrForbidden   = errors.New("仅工作空间所有者或管理员可修改文件设置")
	ErrConflict    = errors.New("文件设置已更新，请重新加载后再保存")
	ErrInvalid     = fmt.Errorf("单文件大小应为 1–%d MiB，分块大小应为 %d–%d MiB", file_policy.MaxFileMB, file_policy.MinChunkMB, file_policy.MaxChunkMB)
	ErrAboveSystem = errors.New("单文件大小不能超过系统上限")
	errUnavailable = errors.New("文件设置不可用")
)

type Settings struct {
	Revision int64 `json:"revision"`
	file_policy.Limits
}

type WorkspaceSettings struct {
	Settings
	SystemRevision      int64 `json:"system_revision"`
	SystemMaxFileSizeMB int   `json:"system_max_file_size_mb"`
	SystemChunkSizeMB   int   `json:"system_chunk_size_mb"`
	Inherit             bool  `json:"inherit"`
	CanEdit             bool  `json:"can_edit"`
}

func System(db *gorm.DB) (Settings, error) {
	var p file_policy.Policy
	if err := db.Where("scope = ?", file_policy.System).Take(&p).Error; err != nil {
		return Settings{}, err
	}
	if !p.Valid() || p.Inherit || p.Revision < 1 {
		return Settings{}, errUnavailable
	}
	return Settings{p.Revision, p.Limits}, nil
}

func SaveSystem(db *gorm.DB, input Settings) (Settings, error) {
	if !input.Valid() {
		return Settings{}, ErrInvalid
	}
	p := file_policy.Policy{Scope: file_policy.System, Revision: input.Revision + 1, Limits: input.Limits}
	if err := save(db, p); err != nil {
		return Settings{}, err
	}
	return Settings{p.Revision, p.Limits}, nil
}

// Resolve reads both policies in one statement for each upload request. A
// missing override inherits the system settings. A missing system row fails
// closed, since silently substituting defaults could raise the configured cap.
func Resolve(db *gorm.DB, workspaceID string) (WorkspaceSettings, error) {
	if workspaceID == "" {
		return WorkspaceSettings{}, ErrForbidden
	}
	var rows []file_policy.Policy
	scope := "workspace:" + workspaceID
	if err := db.Where("scope IN ?", []string{file_policy.System, scope}).Order("scope").Find(&rows).Error; err != nil {
		return WorkspaceSettings{}, err
	}
	var system, override file_policy.Policy
	for _, row := range rows {
		if !row.Valid() || row.Revision < 1 {
			return WorkspaceSettings{}, errUnavailable
		}
		if row.Scope == file_policy.System {
			system = row
		} else {
			override = row
		}
	}
	if system.Revision == 0 || system.Inherit {
		return WorkspaceSettings{}, errUnavailable
	}
	return effective(system, override), nil
}

func effective(system, override file_policy.Policy) WorkspaceSettings {
	settings := WorkspaceSettings{
		Settings:       Settings{Revision: override.Revision, Limits: system.Limits},
		SystemRevision: system.Revision, SystemMaxFileSizeMB: system.MaxFileSizeMB, SystemChunkSizeMB: system.ChunkSizeMB,
		Inherit: override.Revision == 0 || override.Inherit,
	}
	if !settings.Inherit {
		settings.MaxFileSizeMB = min(override.MaxFileSizeMB, system.MaxFileSizeMB)
		settings.ChunkSizeMB = override.ChunkSizeMB
	}
	return settings
}

func Workspace(db *gorm.DB, workspaceID, userID string) (WorkspaceSettings, error) {
	edit, err := files.CanManageWorkspace(db, workspaceID, userID)
	if err != nil {
		return WorkspaceSettings{}, accessError(err)
	}
	settings, err := Resolve(db, workspaceID)
	settings.CanEdit = edit
	return settings, err
}

func accessError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrForbidden
	}
	return err
}

func SaveWorkspace(db *gorm.DB, workspaceID, userID string, input WorkspaceSettings) (WorkspaceSettings, error) {
	var result WorkspaceSettings
	err := db.Transaction(func(tx *gorm.DB) error {
		// Lock the global limit while checking both revisions and saving.
		current, err := Resolve(tx.Clauses(clause.Locking{Strength: "UPDATE"}), workspaceID)
		if err != nil {
			return err
		}
		edit, err := files.CanManageWorkspace(tx, workspaceID, userID)
		if err != nil {
			return accessError(err)
		}
		if !edit {
			return ErrForbidden
		}
		if current.SystemRevision != input.SystemRevision || current.Revision != input.Revision {
			return ErrConflict
		}
		if input.Inherit {
			input.Limits = file_policy.Limits{MaxFileSizeMB: current.SystemMaxFileSizeMB, ChunkSizeMB: current.SystemChunkSizeMB}
		} else if !input.Valid() {
			return ErrInvalid
		} else if input.MaxFileSizeMB > current.SystemMaxFileSizeMB {
			return ErrAboveSystem
		}
		p := file_policy.Policy{Scope: "workspace:" + workspaceID, Revision: current.Revision + 1, Inherit: input.Inherit, Limits: input.Limits}
		if err := save(tx, p); err != nil {
			return err
		}
		result = current
		result.Revision, result.Limits, result.Inherit, result.CanEdit = p.Revision, p.Limits, p.Inherit, true
		return nil
	})
	return result, err
}

// Keep the row and increment its revision on reset to prevent stale writes
// from before an override was created or reset.
func save(db *gorm.DB, p file_policy.Policy) error {
	var res *gorm.DB
	if p.Revision == 1 && p.Scope != file_policy.System {
		res = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&p)
	} else {
		res = db.Model(&p).Where("revision = ?", p.Revision-1).
			Select("revision", "inherit", "max_file_size_mb", "chunk_size_mb", "updated_at").Updates(&p)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}
