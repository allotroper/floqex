package models

import (
	"database/sql"
	"net/url"
	"strings"

	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"gorm.io/gorm"
)

// ListTime 同时接受数据库原生时间和 SQLite 聚合表达式返回的时间文本。
type ListTime struct{ sql.NullTime }

func (t *ListTime) Scan(value any) error {
	if text, ok := value.(string); ok {
		parsed, err := cast.ToTimeE(text)
		if err != nil {
			return err
		}
		value = parsed
	}
	return t.NullTime.Scan(value)
}

// LatestTimeSQL 的列名仅来自固定的查询定义。排序与展示共用同一个时间值。
func LatestTimeSQL(db *gorm.DB, columns ...string) string {
	if db.Dialector.Name() == "postgres" {
		return "GREATEST(" + strings.Join(columns, ", ") + ")"
	}
	greatest := "GREATEST"
	if db.Dialector.Name() == "sqlite" {
		greatest = "MAX"
	}
	for i, column := range columns {
		columns[i] = "COALESCE(" + column + ", '0001-01-01')"
	}
	return "NULLIF(" + greatest + "(" + strings.Join(columns, ", ") + "), '0001-01-01')"
}

// PaginateResources 使用同一组查询条件生成翻页链接。分页器会追加 id DESC 作为同一时间的次序。
func PaginateResources(c *gin.Context, rows *gorm.DB, data any, perPage int, params url.Values) (paginator.Paging, error) {
	query := database.DB.WithContext(c.Request.Context()).Table("(?) AS resources", rows)
	if search := params.Get("q"); search != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(search)
		query = query.Where("LOWER(name) LIKE LOWER(?) ESCAPE '!'", "%"+escaped+"%")
	}
	if params.Get("sort") == "updated_at" {
		query = query.Order("activity_at IS NULL, activity_at DESC")
	} else {
		query = query.Order("created_at IS NULL, created_at DESC")
	}
	baseURL := c.Request.URL.Path
	if len(params) != 0 {
		baseURL += "?" + params.Encode()
	}
	pager := paginator.Paginate(c, query, data, baseURL, perPage, false)
	return pager, query.Error
}
