package filepolicy

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/allotroper/floqex/api/app/models/file_policy"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"github.com/allotroper/floqex/api/library/config"
	"gorm.io/gorm"
)

var (
	ErrImageAccess = errors.New("请同时提交附件输入开关和工作空间列表，空列表表示全部工作空间")
	ErrImageScope  = errors.New("请选择有效且不重复的工作空间，最多 500 个")
)

func validWorkspaceID(s string) bool {
	id, err := strconv.ParseInt(s, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

func systemSettings(p file_policy.Policy) Settings {
	s := Settings{FileLimits: &FileLimits{MaxBytes: int64(p.ChatFileMaxMB) << 20, MaxTotalBytes: int64(p.ChatFileTotalMB) << 20, MaxFiles: p.ChatFileCount}, Revision: p.Revision, Limits: p.Limits, ChatImageRetentionDays: p.ChatImageRetentionDays,
		ChatImagesSource: "admin", ChatImagesEnabled: p.ChatImagesEnabled, ChatImagesWorkspaces: []string{}}
	raw := p.ChatImagesWorkspaces
	if p.ChatImagesEnabled == nil {
		s.ChatImagesSource = "environment"
		s.ChatImagesEnabled = new(config.GetBool("CHAT_IMAGES_ENABLED"))
		raw = config.GetString("CHAT_IMAGES_WORKSPACES")
	}
	if strings.TrimSpace(raw) == "" {
		return s
	}
	seen := map[string]bool{}
	for id := range strings.SplitSeq(raw, ",") {
		id = strings.TrimSpace(id)
		if validWorkspaceID(id) && !seen[id] {
			s.ChatImagesWorkspaces = append(s.ChatImagesWorkspaces, id)
			seen[id] = true
		}
	}
	// A non-empty but malformed restriction must never mean all workspaces.
	if len(s.ChatImagesWorkspaces) == 0 {
		s.ChatImagesEnabled = new(false)
	}
	return s
}

func (s Settings) AllowsImages(workspaceID string) bool {
	return s.ChatImagesEnabled != nil && *s.ChatImagesEnabled && validWorkspaceID(workspaceID) &&
		(len(s.ChatImagesWorkspaces) == 0 || slices.Contains(s.ChatImagesWorkspaces, workspaceID))
}

func applyImageAccess(p *file_policy.Policy, input Settings) error {
	ids := input.ChatImagesWorkspaces
	if input.ChatImagesEnabled == nil && ids == nil {
		return nil
	}
	if input.ChatImagesEnabled == nil || ids == nil {
		return ErrImageAccess
	}
	if len(ids) > 500 {
		return ErrImageScope
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !validWorkspaceID(id) || seen[id] {
			return ErrImageScope
		}
		seen[id] = true
	}
	p.ChatImagesEnabled = input.ChatImagesEnabled
	p.ChatImagesWorkspaces = strings.Join(ids, ",")
	return nil
}

func (s *Settings) loadWorkspaceNames(db *gorm.DB) error {
	if len(s.ChatImagesWorkspaces) == 0 {
		return nil
	}
	var rows []workspace.Workspace
	if err := db.Select("id", "name").Where("id IN ?", s.ChatImagesWorkspaces).Find(&rows).Error; err != nil {
		return err
	}
	s.ChatImageWorkspaceNames = make(map[string]string, len(rows))
	for _, row := range rows {
		s.ChatImageWorkspaceNames[row.ID] = row.Name
	}
	return nil
}
