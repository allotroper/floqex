package dataset_test

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document"
	"github.com/allotroper/floqex/api/app/models/core_dataset_document_segment"
	"github.com/allotroper/floqex/api/app/models/core_dataset_process_rule"
	"github.com/allotroper/floqex/api/app/models/user"
	svc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/cache"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/paginator"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const listSpace, otherSpace = "100000000000001", "100000000000002"

type idleIndexCache struct{ cache.Store }

func (idleIndexCache) Has(string) bool { return false }

func listTime(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC) }

func setupDatasetList(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	t.Cleanup(func() { database.DB = old; conn.Close() })
	if err := db.AutoMigrate(&user.User{}, &core_dataset.CoreDataset{}, &core_dataset.DatasetImage{}, &core_dataset_document.CoreDatasetDocument{},
		&core_dataset_document_segment.CoreDatasetDocumentSegment{}, &core_dataset_process_rule.CoreDatasetProcessRule{}); err != nil {
		t.Fatal(err)
	}

	insert := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	insert("INSERT INTO users(id,name) VALUES(1,'资料员')")
	const name = "手册 GuIde%_! 规范"
	for id := 1; id <= 12; id++ {
		created, updated := listTime(1), listTime(1)
		if id == 3 {
			created, updated = listTime(3), listTime(3)
		} else if id == 4 {
			updated = listTime(4)
		}
		insert("INSERT INTO core_datasets(id,workspace_id,user_id,name,created_at,updated_at) VALUES(?,?,1,?,?,?)",
			id, listSpace, name, created, updated)
	}
	for i, near := range []string{"GuideX_!", "Guide%X!", "Guide%_", "无关"} {
		insert("INSERT INTO core_datasets(id,workspace_id,name,description) VALUES(?,?,?,?)", 13+i, listSpace, near, name)
	}
	insert("INSERT INTO core_datasets(id,workspace_id,name) VALUES(17,?,?)", otherSpace, name)
	insert("INSERT INTO core_dataset_process_rules(id,dataset_id,updated_at) VALUES(8,8,?)", listTime(7))

	doc := func(id, dataset int, space string, enabled bool, status string, hour int) {
		insert("INSERT INTO core_dataset_documents(id,workspace_id,dataset_id,enable,index_status,updated_at) VALUES(?,?,?,?,?,?)",
			id, space, dataset, enabled, status, listTime(hour))
	}
	segment := func(id, dataset, document int, space string, enabled bool, status string, hour int) {
		insert("INSERT INTO core_dataset_document_segments(id,workspace_id,dataset_id,document_id,enable,status,updated_at) VALUES(?,?,?,?,?,?,?)",
			id, space, dataset, document, enabled, status, listTime(hour))
	}
	// 文档和分段必须同时启用且完成。
	doc(1, 1, listSpace, false, "done", 5)
	doc(2, 2, listSpace, true, "done", 1)
	doc(3, 3, listSpace, true, "pending", 2)
	doc(4, 4, listSpace, true, "done", 1)
	segment(1, 1, 1, listSpace, true, "done", 2)
	segment(2, 2, 2, listSpace, false, "done", 6)
	segment(3, 3, 3, listSpace, true, "done", 2)
	segment(4, 4, 4, listSpace, true, "pending", 1)
	// 错配的分段和跨空间子项不能影响状态、计数和时间。
	doc(5, 5, listSpace, true, "done", 1)
	doc(6, 6, listSpace, true, "done", 1)
	doc(7, 7, otherSpace, true, "done", 9)
	segment(5, 5, 6, listSpace, true, "done", 9)
	segment(6, 6, 6, otherSpace, true, "done", 9)
	segment(7, 7, 7, listSpace, true, "done", 9)
	// 两个有效分段属于同一文档，不能重复统计。
	doc(12, 12, listSpace, true, "done", 1)
	doc(13, 12, listSpace, false, "done", 1)
	segment(12, 12, 12, listSpace, true, "done", 3)
	segment(13, 12, 12, listSpace, true, "done", 4)
	insert("UPDATE core_dataset_document_segments SET done_at = ? WHERE id = 12", listTime(8))
}

func TestDatasetList(t *testing.T) {
	t.Setenv("paging.url_query_page", "page")
	setupDatasetList(t)
	const base = "/v1/workspace/" + listSpace + "/datasets"
	router := gin.New()
	router.GET("/v1/workspace/:workspace_id/datasets", new(controller.DatasetController).Show)
	type page struct {
		Datasets []struct {
			core_dataset.CoreDataset
			Searchable *bool `json:"searchable"`
		}
		Pager paginator.Paging
	}
	get := func(t *testing.T, path string, want int) page {
		t.Helper()
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		var data page
		var res struct {
			Status int
			Data   any
		}
		if want == 200 {
			res.Data = &data
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != want || (res.Status == 0) != (want == 200) {
			t.Fatalf("%s: HTTP %d, status %d, want HTTP %d, decode %v", path, rec.Code, res.Status, want, err)
		}
		return data
	}
	search := url.QueryEscape("  guide%_!  ")
	filter := "?q=" + search + "&WorkspaceId=" + otherSpace
	counts := map[string]int64{"1": 1, "2": 1, "3": 1, "4": 1, "5": 1, "6": 1, "12": 2}
	hours := map[string]int{"1": 5, "2": 6, "3": 3, "4": 4, "8": 7, "12": 8}
	const all = "3 12 11 10 9 8 7 6 5 4 2 1"
	for _, tc := range []struct{ name, query, ids string }{
		{"default", filter, all},
		{"legacy name", "?name=" + search, all},
		{"prefer q", filter + "&name=missing", all},
		{"empty result", "?q=missing", ""},
		{"created", filter + "&status=unready&sort=created_at", "3 11 10 9 8 7 6 5 4 2 1"},
		{"updated", filter + "&sort=updated_at", "12 8 2 1 4 3 11 10 9 7 6 5"},
		{"ready", filter + "&status=ready", "12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := get(t, base+tc.query, 200)
			total := len(strings.Fields(tc.ids))
			if first.Pager.TotalCount != int64(total) || len(first.Datasets) != min(total, 10) || first.Pager.TotalPage != (total+9)/10 {
				t.Fatalf("unexpected page: %+v, %d rows", first.Pager, len(first.Datasets))
			}
			rows := first.Datasets
			if total > 10 {
				if first.Pager.NextPageURL == "" {
					t.Fatal("missing next page link")
				}
				rows = append(rows, get(t, first.Pager.NextPageURL, 200).Datasets...)
			}
			var ids []string
			for _, d := range rows {
				ids = append(ids, d.ID)
				if d.Searchable == nil || *d.Searchable != (d.ID == "12") {
					t.Errorf("dataset %s: expected searchable=%t", d.ID, d.ID == "12")
				}
				if d.WorkspaceId != listSpace || d.CreatorName != "资料员" || d.DocumentCount != counts[d.ID] ||
					d.UpdatedAt == nil || !d.UpdatedAt.Equal(listTime(max(1, hours[d.ID]))) {
					t.Errorf("dataset %s: creator %q, count %d, updated %v", d.ID, d.CreatorName, d.DocumentCount, d.UpdatedAt)
				}
			}
			if got := strings.Join(ids, " "); got != tc.ids {
				t.Errorf("got %s, want %s", got, tc.ids)
			}
		})
	}
	for _, query := range []string{"?status=invalid", "?sort=invalid"} {
		t.Run(query, func(t *testing.T) { get(t, base+query, 422) })
	}
	t.Run("image library activity", func(t *testing.T) {
		db := database.DB
		if err := db.Exec("INSERT INTO core_datasets(id, workspace_id, user_id, name, dataset_type, created_at) VALUES (18, ?, 1, '模型图库', 'image', ?)",
			listSpace, listTime(1)).Error; err != nil {
			t.Fatal(err)
		}
		for _, image := range []struct {
			id, hour  int
			workspace string
			enabled   bool
			status    string
			deleted   any
		}{
			{1, 4, listSpace, true, "ready", nil},
			{2, 7, listSpace, false, "disabled", nil},
			{3, 8, listSpace, false, "disabled", listTime(8)},
			{4, 9, otherSpace, true, "ready", nil},
		} {
			if err := db.Exec(`INSERT INTO core_dataset_images(id, workspace_id, dataset_id, upload_id, name, mime_type,
				size_bytes, enabled, status, version, digest, updated_at, deleted_at)
				VALUES (?, ?, 18, ?, 'sample.png', 'image/png', 100, ?, ?, 1, 'digest', ?, ?)`,
				image.id, image.workspace, image.id, image.enabled, image.status, listTime(image.hour), image.deleted).Error; err != nil {
				t.Fatal(err)
			}
		}
		query := "?q=" + url.QueryEscape("模型图库")
		rows := get(t, base+query+"&status=ready", 200).Datasets
		if len(rows) != 1 || rows[0].DatasetType != core_dataset.DatasetTypeImage ||
			rows[0].Searchable == nil || !*rows[0].Searchable || rows[0].DocumentCount != 2 ||
			rows[0].UpdatedAt == nil || !rows[0].UpdatedAt.Equal(listTime(7)) {
			t.Fatalf("unexpected image library metadata: %+v", rows)
		}
	})

	t.Run("content deletion", func(t *testing.T) {
		// 删除已停用的内容，不对外派发索引任务。
		old := cache.Cache
		cache.Cache = &cache.Service{Store: idleIndexCache{}}
		t.Cleanup(func() { cache.Cache = old })
		now := listTime(10)
		database.DB.NowFunc = func() time.Time { return now }
		check := func(id string, count int64) {
			t.Helper()
			rows := get(t, base+"?sort=updated_at", 200).Datasets
			if len(rows) == 0 || rows[0].ID != id || rows[0].UpdatedAt == nil ||
				!rows[0].UpdatedAt.Equal(now) || rows[0].DocumentCount != count {
				t.Fatalf("dataset %s did not reflect the deletion", id)
			}
		}
		if err := svc.DeleteSegment(core_dataset_document_segment.Get("2"), core_dataset_document.Get("2"), core_dataset.Get("2")); err != nil {
			t.Fatal(err)
		}
		check("2", 1)
		now = listTime(11)
		if err := svc.DeleteDocument(core_dataset_document.Get("1"), core_dataset.Get("1")); err != nil {
			t.Fatal(err)
		}
		check("1", 0)
	})
}
