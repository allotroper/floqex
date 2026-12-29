// Package filepolicy resolves the global upload limit and per-workspace overrides.
package filepolicy

import (
	"errors"
	"fmt"
	"strings"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/services/files"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrForbidden   = errors.New("仅工作空间所有者或管理员可修改文件设置")
	ErrConflict    = errors.New("文件设置已更新，请重新加载后再保存")
	ErrInvalid     = fmt.Errorf("单文件大小应为 1–%d MiB，分块大小应为 %d–%d MiB", file_policy.MaxFileMB, file_policy.MinChunkMB, file_policy.MaxChunkMB)
	ErrRetention   = errors.New("附件保留天数必须为有效的正整数")
	ErrAboveSystem = errors.New("单文件大小不能超过系统上限")
	errUnavailable = errors.New("文件设置不可用")
)

// Chat limits are independent of dataset uploads. The image sublimit is unchanged.
type FileLimits struct {
	MaxBytes      int64 `json:"max_bytes"`
	MaxTotalBytes int64 `json:"max_total_bytes"`
	MaxFiles      int   `json:"max_files"`
}

var ErrChatLimits = fmt.Errorf("每条消息可设 1 至 %d 个附件，单个文件上限可设 1 至 100 MiB，每条消息总大小上限可设 12 至 400 MiB 且不能小于单个文件上限", file_policy.MaxChatFileCount)

func (l FileLimits) ValidChat() bool {
	return l.MaxFiles >= 1 && l.MaxFiles <= file_policy.MaxChatFileCount && l.MaxBytes >= 1<<20 && l.MaxBytes <= file_policy.MaxFileMB<<20 &&
		l.MaxTotalBytes >= 12<<20 && l.MaxTotalBytes <= 4*file_policy.MaxFileMB<<20 && l.MaxBytes <= l.MaxTotalBytes &&
		l.MaxBytes%(1<<20) == 0 && l.MaxTotalBytes%(1<<20) == 0
}

type Settings struct {
	FileLimits              *FileLimits       `json:"file_limits,omitempty"`
	ChatImageWorkspaceNames map[string]string `json:"chat_image_workspace_names,omitempty"`
	ChatImagesEnabled       *bool             `json:"chat_images_enabled,omitempty"`
	ChatImagesWorkspaces    []string          `json:"chat_images_workspaces,omitzero"`
	ChatImagesSource        string            `json:"chat_images_source,omitempty"`
	Revision                int64             `json:"revision"`
	ChatImageRetentionDays  int               `json:"chat_image_retention_days,omitempty"`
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

// Dates must remain representable in the API and in browser date controls.
func ValidRetention(days int) bool { return days > 0 && days <= 365*7900 }

func System(db *gorm.DB) (Settings, error) {
	var p file_policy.Policy
	if err := db.Where("scope = ?", file_policy.System).Take(&p).Error; err != nil {
		return Settings{}, err
	}
	if !p.Valid() || p.Inherit || p.Revision < 1 {
		return Settings{}, errUnavailable
	}
	return systemSettings(p), nil
}

// AdminSettings resolves names in a single query, outside the upload path.
func AdminSettings(db *gorm.DB) (Settings, error) {
	s, err := System(db)
	if err != nil {
		return Settings{}, err
	}
	err = s.loadWorkspaceNames(db)
	return s, err
}

func SaveSystem(db *gorm.DB, input Settings) (Settings, error) {
	if !input.Valid() {
		return Settings{}, ErrInvalid
	}
	var result Settings
	err := db.Transaction(func(tx *gorm.DB) error {
		// Preserve the stored NULL, not the effective environment value, on
		// writes by old clients and changes to unrelated file settings.
		var p file_policy.Policy
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("scope = ?", file_policy.System).Take(&p).Error; err != nil {
			return err
		}
		if p.Revision != input.Revision {
			return ErrConflict
		}
		if l := input.FileLimits; l != nil {
			if !l.ValidChat() {
				return ErrChatLimits
			}
			p.ChatFileMaxMB, p.ChatFileTotalMB = int(l.MaxBytes>>20), int(l.MaxTotalBytes>>20)
			p.ChatFileCount = l.MaxFiles
		}
		if input.ChatImageRetentionDays != 0 {
			p.ChatImageRetentionDays = input.ChatImageRetentionDays
		}
		if !ValidRetention(p.ChatImageRetentionDays) {
			return ErrRetention
		}
		originalScope := strings.Join(systemSettings(p).ChatImagesWorkspaces, ",")
		if err := applyImageAccess(&p, input); err != nil {
			return err
		}
		p.Revision++
		p.Limits = input.Limits
		result = systemSettings(p)
		if err := result.loadWorkspaceNames(tx); err != nil {
			return err
		}
		// An existing, now deleted workspace must not block switching off or an
		// unrelated upload policy update.
		if input.ChatImagesEnabled != nil && (*input.ChatImagesEnabled || p.ChatImagesWorkspaces != originalScope) && len(result.ChatImageWorkspaceNames) != len(result.ChatImagesWorkspaces) {
			return ErrImageScope
		}
		return save(tx, p)
	})
	return result, err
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
	return effective(system, override, workspaceID), nil
}

func effective(system, override file_policy.Policy, workspaceID string) WorkspaceSettings {
	enabled := systemSettings(system).AllowsImages(workspaceID)
	settings := WorkspaceSettings{
		Settings:       Settings{FileLimits: systemSettings(system).FileLimits, Revision: override.Revision, Limits: system.Limits, ChatImagesEnabled: &enabled},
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
		columns := []string{"revision", "inherit", "max_file_size_mb", "chunk_size_mb", "updated_at"}
		if p.Scope == file_policy.System {
			columns = append(columns, "chat_file_max_mb", "chat_file_total_mb", "chat_file_count", "chat_image_retention_days", "chat_images_enabled", "chat_images_workspaces")
		}
		res = db.Model(&p).Where("revision = ?", p.Revision-1).Select(columns).Updates(&p)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}
