package files

import (
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/workspace"
	"gorm.io/gorm"
)

// Return display fields only. In particular, an upload's object key, hash,
// multipart credentials and path must never travel in a list response.
type Item struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Extension     string     `json:"extension"`
	FileSize      int64      `json:"file_size"`
	WorkspaceID   string     `json:"workspace_id"`
	WorkspaceName string     `json:"workspace_name"`
	UserID        string     `json:"user_id"`
	UserName      string     `json:"user_name"`
	CreatedAt     *time.Time `json:"created_at"`
	Archived      bool       `json:"archived"`
}

type Search struct {
	Page    int    `form:"page,default=1" binding:"min=1,max=10000000"`
	PerPage int    `form:"per_page,default=20" binding:"min=1,max=100"`
	Keyword string `form:"keyword" binding:"max=255"`
}

type Filter struct {
	Search
	WorkspaceID string `form:"workspace_id"`
	Extension   string `form:"extension" binding:"max=32"`
	Archived    bool   `form:"archived"`
}

type Page struct {
	Items        []Item `json:"items"`
	Total        int64  `json:"total"`
	TotalBytes   int64  `json:"total_bytes"`
	CanManageAll bool   `json:"can_manage_all"`
}

var escapeLike = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func pattern(keyword string) string {
	return "%" + escapeLike.Replace(strings.ToLower(keyword)) + "%"
}

func (m Manager) List(q Filter) (Page, error) {
	page := Page{Items: []Item{}, CanManageAll: m.all}
	query := m.files.Joins("LEFT JOIN workspaces AS w ON w.id = upload_storages.workspace_id").
		Joins("LEFT JOIN users AS u ON u.id = upload_storages.user_id")
	if q.Archived {
		query = query.Where("upload_storages.archived_at IS NOT NULL")
	} else {
		query = query.Where("upload_storages.archived_at IS NULL")
	}
	if q.WorkspaceID != "" {
		query = query.Where("upload_storages.workspace_id = ?", q.WorkspaceID)
	}
	if extension := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(q.Extension)), "."); extension != "" {
		query = query.Where("LOWER(upload_storages.extension) = ?", extension)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		match := pattern(keyword)
		query = query.Where("LOWER(upload_storages.name) LIKE ? ESCAPE '!' OR LOWER(w.name) LIKE ? ESCAPE '!' OR LOWER(u.name) LIKE ? ESCAPE '!'", match, match, match)
	}

	var totals struct {
		Count int64
		Bytes int64
	}
	if err := query.Session(&gorm.Session{}).
		Select("COUNT(*) AS count, COALESCE(SUM(upload_storages.file_size), 0) AS bytes").
		Scan(&totals).Error; err != nil {
		return Page{}, err
	}
	page.Total, page.TotalBytes = totals.Count, totals.Bytes
	err := query.Select(`upload_storages.id, upload_storages.name, upload_storages.extension,
		upload_storages.file_size, upload_storages.workspace_id, w.name AS workspace_name,
		upload_storages.user_id, u.name AS user_name, upload_storages.created_at,
		upload_storages.archived_at IS NOT NULL AS archived`).
		Order("upload_storages.id DESC").Offset((q.Page - 1) * q.PerPage).Limit(q.PerPage).Scan(&page.Items).Error
	return page, err
}

type WorkspaceItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func AdminWorkspaces(db *gorm.DB, q Search) ([]WorkspaceItem, int64, error) {
	query := db.Model(&workspace.Workspace{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		query = query.Where("LOWER(name) LIKE ? ESCAPE '!'", pattern(keyword))
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []WorkspaceItem{}
	err := query.Select("id, name").Order("id DESC").Offset((q.Page - 1) * q.PerPage).Limit(q.PerPage).Scan(&items).Error
	return items, total, err
}

type Original struct {
	Name     string
	Path     string `json:"-"`
	FileSize int64
}

func (m Manager) Original(id string) (Original, error) {
	var file Original
	err := m.files.Select("name, path, file_size").Where("id = ? AND archived_at IS NULL", id).Take(&file).Error
	return file, err
}

var ErrName = errors.New("请填写有效文件名，保留原扩展名，不能包含路径或控制字符")

func (m Manager) Rename(id, name string) error {
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ErrName
	}
	name = strings.TrimSpace(name)
	ext := path.Ext(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 255 ||
		strings.ContainsAny(name, "/\\") ||
		len(ext) <= 1 || strings.Trim(strings.TrimSuffix(name, ext), ". ") == "" {
		return ErrName
	}
	var old struct{ Extension string }
	if err := m.files.Select("extension").Where("id = ? AND archived_at IS NULL", id).Take(&old).Error; err != nil {
		return err
	}
	if !strings.EqualFold(ext[1:], old.Extension) {
		return ErrName
	}
	return update(m.files.Where("id = ? AND extension = ? AND archived_at IS NULL", id, old.Extension), "name", name)
}

// Archive hides the upload from future imports. A stored object may be shared
// by duplicate uploads or an indexing job and is never deleted here.
func (m Manager) Archive(id string, archived bool) error {
	var when *time.Time
	if archived {
		now := time.Now()
		when = &now
	}
	return update(m.files.Where("id = ?", id), "archived_at", when)
}

func update(query *gorm.DB, field string, value any) error {
	result := query.UpdateColumns(map[string]any{field: value, "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
