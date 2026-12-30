package dataset_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/models/core_dataset"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
)

func TestImageDatasetHTTP(t *testing.T) {
	setupDatasetList(t)
	oldNode := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = oldNode })
	if err := database.DB.AutoMigrate(&core_provider.CoreProvider{}, &core_provider_model.CoreProviderModel{}, &core_dataset.ImageIndexJob{}); err != nil {
		t.Fatal(err)
	}
	created, err := provider.CreateProvider(listSpace, "dashscope", json.RawMessage(`{"host":"https://example.invalid","secret_key":"gallery-fixture-secret"}`),
		"fixture", json.RawMessage(`{"model_name":"qwen3-vl-embedding","model_type":"multimodal-embedding","dimension":1024}`))
	if err != nil || len(created.Models) != 1 {
		t.Fatalf("create provider: %v", err)
	}

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("current_user_id", "100000000000003"); c.Next() })
	routes := r.Group("/:workspace_id/datasets")
	c := new(controller.DatasetController)
	routes.POST("/image-store", c.ImageStore)
	routes.GET("/:dataset_id", c.Get)
	routes.GET("/:dataset_id/process-rule", c.ShowProcessRule)
	routes.GET("/:dataset_id/images", c.ListImages)
	routes.GET("/:dataset_id/images/:image_id/content", c.ImageContent)
	routes.PUT("/:dataset_id/images/:image_id/status", c.SetImageEnabled)
	routes.POST("/:dataset_id/image-hit-testing", c.ImageHitTesting)
	routes.DELETE("/:dataset_id", c.Destroy)

	call := func(method, path, typ string, body io.Reader, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		req.Header.Set("Content-Type", typ)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != status || strings.Contains(rec.Body.String(), "gallery-fixture-secret") {
			t.Fatalf("%s %s: HTTP %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	const workspace = "/" + listSpace + "/datasets"
	const other = "/" + otherSpace + "/datasets"
	createBody := `{"name":"实拍图","embedding_provider_id":"` + created.ID + `","embedding_provider_model_id":"` + created.Models[0].ID + `"}`
	call("POST", other+"/image-store", "application/json", strings.NewReader(createBody), 422)
	raw := call("POST", workspace+"/image-store", "application/json", strings.NewReader(createBody), 201)
	var result struct {
		Data struct {
			Dataset core_dataset.CoreDataset `json:"dataset"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || result.Data.Dataset.ID == "" || result.Data.Dataset.DatasetType != "image" {
		t.Fatalf("image dataset response: %s (%v)", raw, err)
	}
	id := "/" + result.Data.Dataset.ID
	call("GET", workspace+id+"/process-rule", "", nil, 200)
	if list := call("GET", workspace+id+"/images", "", nil, 200); !bytes.Contains(list, []byte(`"images":[]`)) {
		t.Fatalf("empty image list: %s", list)
	}
	call("GET", other+id, "", nil, 404)
	call("GET", other+id+"/images", "", nil, 404)
	call("GET", other+id+"/images/100000000000009/content", "", nil, 404)
	call("DELETE", other+id, "", nil, 404)
	call("PUT", workspace+id+"/images/100000000000009/status", "application/json", strings.NewReader(`{}`), 422)
	call("PUT", workspace+id+"/images/100000000000009/status", "application/json", strings.NewReader(`{"enabled":false}`), 404)

	query := func(fields map[string]string, photo bool) (*bytes.Buffer, string) {
		t.Helper()
		body := new(bytes.Buffer)
		form := multipart.NewWriter(body)
		for key, value := range fields {
			if err := form.WriteField(key, value); err != nil {
				t.Fatal(err)
			}
		}
		if photo {
			part, err := form.CreateFormFile("image", "query.png")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = part.Write([]byte("fake-png"))
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		return body, form.FormDataContentType()
	}
	for _, fields := range []map[string]string{
		{"text": "chair", "score_threshold": "NaN"},
		{"text": "chair", "top_k": "0"},
		{"top_k": "3"},
	} {
		body, typ := query(fields, false)
		call("POST", workspace+id+"/image-hit-testing", typ, body, 422)
	}
	body, typ := query(map[string]string{"text": "chair"}, true)
	call("POST", workspace+id+"/image-hit-testing", typ, body, 422)
	body, typ = query(map[string]string{"text": "chair", "score_threshold": "0"}, false)
	call("POST", other+id+"/image-hit-testing", typ, body, 404)
	call("DELETE", workspace+id, "", nil, 200)
	call("GET", workspace+id, "", nil, 404)
}
