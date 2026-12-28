package files

import (
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/attachment"
	"github.com/allotroper/floqex/api/app/models/workspace"
	"gorm.io/gorm"
)

// Return display fields only. In particular, an upload's object key, hash,
// multipart credentials and path must never travel in a list response.
type Item struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	Origin        string     `json:"origin,omitempty"`
	Status        string     `json:"status,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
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
	Type        string `form:"type" binding:"omitempty,oneof=datasets image document file"`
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

// Keep the combined view strictly read-only. m.files retains the dataset
// scope for all mutations and downloads, including those by an administrator.
func (m Manager) listRows(q Filter) *gorm.DB {
	db := m.files.Session(&gorm.Session{NewDB: true})
	uploads := m.files.Select(`id, name, type, extension, file_size, workspace_id, user_id, created_at,
		archived_at IS NOT NULL AS archived, '' AS origin, '' AS status, NULL AS expires_at`)
	if q.Archived {
		return db.Table("(?) AS f", uploads.Where("archived_at IS NOT NULL"))
	}
	uploads = uploads.Where("archived_at IS NULL")
	if !m.admin || q.Type == "datasets" {
		return db.Table("(?) AS f", uploads)
	}

	// Images have no stored client filename. Use the row number, never the
	// private file handle. An API key must not be joined to a user by ID.
	const imageExt = "CASE WHEN mime_type = 'image/jpeg' THEN 'jpg' ELSE SUBSTR(mime_type, 7) END"
	const displayName = `CASE WHEN kind = 'image' THEN CONCAT('对话图片-', id, '.', ` + imageExt + `) ELSE name END`
	// Identical content in a different document format is a separate file.
	// Keep unknown legacy names separate from recognized formats.
	const documentFormat = `CASE WHEN kind = 'document' THEN
		CASE
			WHEN LOWER(name) LIKE '%.txt' THEN 'txt'
			WHEN LOWER(name) LIKE '%.md' THEN 'md'
			WHEN LOWER(name) LIKE '%.markdown' THEN 'markdown'
			WHEN LOWER(name) LIKE '%.csv' THEN 'csv'
			WHEN LOWER(name) LIKE '%.docx' THEN 'docx'
			WHEN LOWER(name) LIKE '%.pdf' THEN 'pdf'
			WHEN LOWER(name) LIKE '%.xlsx' THEN 'xlsx'
			WHEN LOWER(name) LIKE '%.pptx' THEN 'pptx'
			ELSE LOWER(name)
		END END`
	const sameFile = `PARTITION BY workspace_id, app_id, origin, actor_kind, actor_id,
		kind, mime_type, ` + documentFormat + `, size_bytes, sha256, CASE WHEN sha256 = '' THEN id END`
	ranked := db.Model(&attachment.File{}).
		Select(`id, `+displayName+` AS name,
			kind AS type, CASE WHEN kind = 'image' THEN `+imageExt+` ELSE '' END AS extension,
			size_bytes AS file_size, workspace_id, CASE WHEN actor_kind = 'user' THEN actor_id END AS user_id,
			created_at, FALSE AS archived, origin,
			FIRST_VALUE(status) OVER (`+sameFile+` ORDER BY CASE WHEN status = 'bound' THEN 0 ELSE 1 END, id DESC) AS status,
			FIRST_VALUE(id) OVER (`+sameFile+` ORDER BY expires_at DESC, id DESC) AS expiry_id,
			ROW_NUMBER() OVER (`+sameFile+` ORDER BY
				CASE WHEN ? <> '' AND LOWER(`+displayName+`) LIKE ? ESCAPE '!' THEN 0 ELSE 1 END,
				CASE WHEN status = 'bound' THEN 0 ELSE 1 END, id DESC) AS file_rank`,
			strings.TrimSpace(q.Keyword), pattern(strings.TrimSpace(q.Keyword))).
		Where("status IN ? AND expires_at > ? AND deleted_at IS NULL AND size_bytes > 0",
			[]string{attachment.Pending, attachment.Bound}, db.NowFunc().UTC()).
		Where("(origin IN ('plaza', 'debug') AND actor_kind = 'user') OR (origin = 'api' AND actor_kind = 'key')").
		Where("(kind = 'image' AND mime_type IN ('image/png', 'image/jpeg', 'image/webp')) OR (kind = 'file' AND name <> '') OR (kind = 'document' AND origin = 'plaza' AND name <> '')")
	if q.Type != "" {
		ranked = ranked.Where("kind = ?", q.Type)
	}
	if q.WorkspaceID != "" {
		ranked = ranked.Where("workspace_id = ?", q.WorkspaceID)
	}
	// Select the expiry from its original typed column for SQLite.
	chat := db.Table("(?) AS ranked", ranked).
		Select(`ranked.id, ranked.name, ranked.type, ranked.extension, ranked.file_size, ranked.workspace_id,
			ranked.user_id, ranked.created_at, ranked.archived, ranked.origin, ranked.status, latest.expires_at`).
		Joins("JOIN chat_attachments AS latest ON latest.id = ranked.expiry_id").
		Where("ranked.file_rank = 1")
	if q.Type != "" {
		return db.Table("(?) AS f", chat)
	}
	// SQLite infers the expiry column's timestamp type from the last arm.
	return db.Table("(? UNION ALL ?) AS f", uploads, chat)
}

func (m Manager) List(q Filter) (Page, error) {
	const uploader = "CASE WHEN f.origin = 'api' THEN 'API Key' ELSE u.name END"
	page := Page{Items: []Item{}, CanManageAll: m.all}
	query := m.listRows(q).Joins("LEFT JOIN workspaces AS w ON w.id = f.workspace_id").
		Joins("LEFT JOIN users AS u ON u.id = f.user_id")
	if q.Type != "" {
		query = query.Where("f.type = ?", q.Type)
	}
	if q.WorkspaceID != "" {
		query = query.Where("f.workspace_id = ?", q.WorkspaceID)
	}
	if extension := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(q.Extension)), "."); extension != "" {
		query = query.Where("LOWER(f.extension) = ? OR (f.type IN ('document','file') AND LOWER(f.name) LIKE ? ESCAPE '!')",
			extension, "%."+escapeLike.Replace(extension))
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		match := pattern(keyword)
		query = query.Where("LOWER(f.name) LIKE ? ESCAPE '!' OR LOWER(w.name) LIKE ? ESCAPE '!' OR LOWER("+uploader+") LIKE ? ESCAPE '!'", match, match, match)
	}

	var totals struct {
		Count int64
		Bytes int64
	}
	if err := query.Session(&gorm.Session{}).
		Select("COUNT(*) AS count, COALESCE(SUM(f.file_size), 0) AS bytes").
		Scan(&totals).Error; err != nil {
		return Page{}, err
	}
	page.Total, page.TotalBytes = totals.Count, totals.Bytes
	err := query.Select("f.*, w.name AS workspace_name, " + uploader + " AS user_name").
		Order("f.id DESC, f.type ASC").Offset((q.Page - 1) * q.PerPage).Limit(q.PerPage).Scan(&page.Items).Error
	if err != nil {
		return Page{}, err
	}
	for i := range page.Items {
		item := &page.Items[i]
		if item.Origin == "" {
			continue
		}
		item.ID = "chat_" + item.ID
		if item.Type == "document" || item.Type == "file" {
			item.Extension = strings.ToLower(strings.TrimPrefix(path.Ext(item.Name), "."))
		}
	}
	return page, nil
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
