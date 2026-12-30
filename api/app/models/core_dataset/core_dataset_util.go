package core_dataset

import (
	"fmt"
	"net/url"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
)

func Get(idstr string) (coreDataset CoreDataset) {
	database.DB.Where("id", idstr).First(&coreDataset)
	return
}

func GetBy(field, value string) (coreDataset CoreDataset) {
	database.DB.Where(fmt.Sprintf("%s = ?", field), value).First(&coreDataset)
	return
}

func GetMulti(wheres map[string]interface{}) (coreDataset CoreDataset) {
	database.DB.Where(wheres).First(&coreDataset)
	return
}

func All() (coreDatasets []CoreDataset) {
	database.DB.Find(&coreDatasets)
	return
}

func IsExist(field, value string) bool {
	var count int64
	database.DB.Model(CoreDataset{}).Where(fmt.Sprintf("%s = ?", field), value).Count(&count)
	return count > 0
}

type ListOptions struct {
	Search, Sort, Status string
}

type ListItem struct {
	CoreDataset
	Searchable bool            `json:"searchable"`
	Documents  int64           `json:"-"`
	AuthorName string          `json:"-"`
	ActivityAt models.ListTime `json:"-"`
}

func Paginate(c *gin.Context, perPage int, workspaceID string, opts ListOptions) ([]ListItem, paginator.Paging, error) {
	db := database.DB.WithContext(c.Request.Context())
	// 同一文档可能有多个分段。文档计数包含未启用的文档，只有父子均启用且索引完成才算就绪。
	content := db.Table("core_dataset_documents AS d").
		Select(`d.dataset_id, COUNT(DISTINCT d.id) AS documents,
			MAX(CASE WHEN d.enable AND d.index_status = ? AND s.enable AND s.status = ? THEN 1 ELSE 0 END) AS ready,
			MAX(COALESCE(d.updated_at, d.created_at)) AS document_at,
			MAX(COALESCE(s.updated_at, s.created_at)) AS segment_at, MAX(s.done_at) AS indexed_at`,
			document.IndexStatusDone, document.IndexStatusDone).
		Joins(`LEFT JOIN core_dataset_document_segments AS s ON s.workspace_id = d.workspace_id
			AND s.dataset_id = d.dataset_id AND s.document_id = d.id`).
		Where("d.workspace_id = ?", workspaceID).
		Group("d.dataset_id")
	rules := db.Table("core_dataset_process_rules").
		Select("dataset_id, MAX(COALESCE(updated_at, created_at)) AS rule_at").
		Group("dataset_id")
	images := db.Table("core_dataset_images AS i").
		Select("i.dataset_id, COUNT(*) AS images, MAX(CASE WHEN i.enabled AND i.status = 'ready' THEN 1 ELSE 0 END) AS ready, MAX(i.updated_at) AS updated_at").
		Where("i.workspace_id = ? AND i.deleted_at IS NULL", workspaceID).
		Group("i.dataset_id")
	latest := models.LatestTimeSQL(db, "k.created_at", "k.updated_at", "docs.document_at", "docs.segment_at", "docs.indexed_at", "rules.rule_at", "images.updated_at")
	count := "CASE WHEN k.dataset_type = 'image' THEN COALESCE(images.images, 0) ELSE COALESCE(docs.documents, 0) END"
	ready := "(CASE WHEN k.dataset_type = 'image' THEN COALESCE(images.ready, 0) ELSE COALESCE(docs.ready, 0) END) = 1"
	rows := db.Table("core_datasets AS k").
		Select("k.*, u.name AS author_name, "+count+" AS documents, "+ready+" AS searchable, "+latest+" AS activity_at").
		Joins("LEFT JOIN users AS u ON u.id = k.user_id").
		Joins("LEFT JOIN (?) AS docs ON docs.dataset_id = k.id", content).
		Joins("LEFT JOIN (?) AS rules ON rules.dataset_id = k.id", rules).
		Joins("LEFT JOIN (?) AS images ON images.dataset_id = k.id", images).
		Where("k.workspace_id = ?", workspaceID)

	params := url.Values{}
	if opts.Status != "" {
		rows = rows.Where("("+ready+") = ?", opts.Status == "ready")
		params.Set("status", opts.Status)
	}
	if opts.Search != "" {
		params.Set("q", opts.Search)
	}
	if opts.Sort != "" {
		params.Set("sort", opts.Sort)
	}
	var datasets []ListItem
	pager, err := models.PaginateResources(c, rows, &datasets, perPage, params)
	return datasets, pager, err
}
