package provider_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/define"
	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/provider"
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	"github.com/allotroper/floqex/api/app/services/dataset"
	svc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	providers      = "/100000000000001/providers"
	otherProviders = "/100000000000002/providers"
	host           = "https://example.invalid/gateway/v1"
	llm            = `{"model_name":"sample","model_type":"llm"}`
	embedding      = `{"model_name":"sample","model_type":"text-embedding"}`
)

func setup(t *testing.T) *gin.Engine {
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
	oldDB, oldNode := database.DB, snowflake.Node
	t.Cleanup(func() {
		database.DB, snowflake.Node = oldDB, oldNode
		conn.Close()
	})
	database.DB = db
	snowflake.InitSnowflakeNode()
	if err := db.AutoMigrate(&core_provider.CoreProvider{}, &core_provider_model.CoreProviderModel{}); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	c := &controller.ProviderController{}
	r.GET("/plates/:base", c.ShowPlates)
	p := r.Group("/:workspace_id/providers")
	p.GET("", c.Show)
	p.POST("", c.Store)
	p.PUT("/:provider_id", c.Update)
	p.DELETE("/:provider_id", c.Destroy)
	p.POST("/:provider_id/models", c.AddModel)
	p.PUT("/:provider_id/models/:model_id", c.UpdateModel)
	p.DELETE("/:provider_id/models/:model_id", c.RemoveModel)
	p.POST("/:provider_id/models/:model_id/test", c.TestConnection)
	return r
}

func call(t *testing.T, r *gin.Engine, method, path, body string, want int, data any) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "fixture-key") {
		t.Fatal("response exposed secret")
	}
	var resp struct {
		Status  int             `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if rec.Code != want || (resp.Status == 0) != (want < 400) {
		t.Fatalf("%s %s got HTTP %d, business status %d; want HTTP %d", method, path, rec.Code, resp.Status, want)
	}
	if data != nil {
		if err := json.Unmarshal(resp.Data, data); err != nil {
			t.Fatal(err)
		}
	}
	return resp.Message
}

func payload(protocol, address, key, extra string) string {
	return fmt.Sprintf(`{"provider":%q,"remark":"example","settings":{"host":%q,"secret_key":%q}%s}`, protocol, address, key, extra)
}

func TestProviderProtocols(t *testing.T) {
	r := setup(t)
	protocols := []string{"openai", "openai-responses", "anthropic", "gemini"}
	for kind, field := range map[string]string{"credential": "host", "model": "model_type"} {
		var plates map[string]map[string][]string
		call(t, r, "GET", "/plates/"+kind, "", 200, &plates)
		if len(plates) != len(protocols)+1 || len(plates["dashscope"][field]) != 1 {
			t.Fatalf("%s has %d protocols", kind, len(plates))
		}
		for _, protocol := range protocols {
			if len(plates[protocol][field]) != 1 {
				t.Fatalf("missing %s.%s", protocol, field)
			}
		}
	}
	for _, protocol := range protocols {
		t.Run(protocol, func(t *testing.T) {
			var p core_provider.CoreProvider
			call(t, r, "POST", providers, payload(protocol, host+"/", "fixture-key", `,"models":[`+llm+`]`), 201, &p)
			if p.ID == "" || !p.IsAvailable || p.ProviderName != protocol || len(p.Models) != 1 || p.Models[0].ProviderId != p.ID || p.Models[0].ID == "" || p.SecretConfigData["secret_key"] != define.VisibleHidden || p.SecretConfigData["host"] != host {
				t.Fatal("missing model, protocol or masked credentials")
			}
			m := p.Models[0]
			name, model, err := svc.ResolveWorkspaceProviderModel(p.WorkspaceId, p.ID, m.ID, "llm")
			if err != nil || name != protocol || model != "sample" {
				t.Fatalf("failed to reload model: %v", err)
			}
			models := providers + "/" + p.ID + "/models"
			call(t, r, "POST", models, `{"model":`+llm+`}`, 422, nil)
			if protocol == "gemini" {
				for _, id := range []string{"models/", "../x", ".", "..", "foo/bar", "models/a/b", "a#b", "a%2fb", "a?b", "a b", `a\b`} {
					call(t, r, "POST", models, fmt.Sprintf(`{"model":{"model_name":%q,"model_type":"llm"}}`, id), 422, nil)
				}
				var m core_provider_model.CoreProviderModel
				call(t, r, "POST", models, `{"model":{"model_name":"models/gemini-test","model_type":"llm"}}`, 201, &m)
				if m.ModelName != "models/gemini-test" {
					t.Fatal("model name was rewritten")
				}
				call(t, r, "DELETE", models+"/"+m.ID, "", 200, nil)
			}
			want := 422
			if protocol == "openai" {
				want = 201
			}
			for _, typ := range []string{"text-embedding", "reranker"} {
				call(t, r, "POST", models, `{"model":{"model_name":"other","model_type":"`+typ+`"}}`, want, nil)
			}
			call(t, r, "POST", models, `{"model":{"model_name":"other","model_type":"bad"}}`, 422, nil)
			call(t, r, "POST", otherProviders+"/"+p.ID+"/models", `{"WorkspaceId":"`+p.WorkspaceId+`","model":{"model_name":"forged","model_type":"llm"}}`, 422, nil)
		})
	}
	var all []core_provider.CoreProvider
	call(t, r, "GET", providers+"?model_type=llm", "", 200, &all)
	if len(all) != 4 {
		t.Fatal("missing providers after reload")
	}
	for _, p := range all {
		if len(p.Models) != 1 || p.Models[0].ModelType != "llm" || p.SecretConfigData["secret_key"] != define.VisibleHidden {
			t.Fatal("incorrect model filter or credential masking")
		}
	}
	call(t, r, "GET", otherProviders+"?WorkspaceId=100000000000001", "", 200, &all)
	if len(all) != 0 {
		t.Fatal("query overrode workspace")
	}

	for _, body := range []string{
		payload("unknown", host, "fixture-key", ""),
		payload("openai", host, define.DisplayHidden, ""),
		payload("openai", host, define.VisibleHidden, ""),
		payload("openai", host, "   ", ""),
		payload("openai", "ftp://example.invalid", "fixture-key", ""),
		payload("openai", "https://example.invalid:65536", "fixture-key", ""),
		payload("openai", "https://example.invalid:0", "fixture-key", ""),
		payload("openai", host, "a\nb", ""),
		payload("openai", "https://user@example.invalid", "fixture-key", ""),
		payload("openai", host+"?key=a", "fixture-key", ""),
		payload("openai", host+"#fragment", "fixture-key", ""),
		payload("gemini", host, "fixture-key", `,"models":[`+llm+`,`+embedding+`]`),
		payload("openai", host, "fixture-key", `,"models":[`+llm+`,`+llm+`]`),
		payload("anthropic", host, "fixture-key", `,"models":[{"model_name":" ","model_type":"llm"}]`),
	} {
		call(t, r, "POST", providers, body, 422, nil)
	}

	if err := database.DB.Exec(`CREATE TRIGGER fail_model BEFORE INSERT ON core_provider_models BEGIN SELECT RAISE(ABORT,'fixture-key'); END`).Error; err != nil {
		t.Fatal(err)
	}
	call(t, r, "POST", providers, payload("anthropic", host, "fixture-key", `,"models":[`+llm+`]`), 500, nil)
	call(t, r, "GET", providers, "", 200, &all)
	if len(all) != 4 {
		t.Fatal("failed creation left a partial provider")
	}

	// Older retrieval settings resolve a reranker by name through the same list.
	raw := json.RawMessage(`{"rerank_enable":true,"rerank_model":"other"}`)
	normalized, err := dataset.NormalizeRetrievalMethodRaw("100000000000001", raw)
	var retrieval struct {
		ProviderID string `json:"rerank_provider_id"`
		ModelID    string `json:"rerank_provider_model_id"`
	}
	if err != nil || json.Unmarshal(normalized, &retrieval) != nil || retrieval.ProviderID == "" || retrieval.ModelID == "" {
		t.Fatal("legacy retrieval could not resolve OpenAI reranker")
	}
	if err := database.DB.Migrator().DropTable(&core_provider_model.CoreProviderModel{}); err != nil {
		t.Fatal(err)
	}
	call(t, r, "GET", providers, "", 500, nil)
	if _, err := dataset.NormalizeRetrievalMethodRaw("100000000000001", raw); !errors.Is(err, svc.ErrStorage) {
		t.Fatal("failed provider lookup was treated as a missing model")
	}
}

func TestProviderUpdates(t *testing.T) {
	r := setup(t)
	var p core_provider.CoreProvider
	call(t, r, "POST", providers, payload("openai", host, "fixture-key", ""), 201, &p)
	path := providers + "/" + p.ID
	var m core_provider_model.CoreProviderModel
	call(t, r, "POST", path+"/models", `{"model":`+embedding+`}`, 201, &m)
	for _, body := range []string{
		payload("openai", host+"/new", define.DisplayHidden, ""),
		payload("anthropic", host, "new-fixture-key", ""),
	} {
		call(t, r, "PUT", path, body, 422, nil)
	}
	modelPath := path + "/models/" + m.ID
	call(t, r, "PUT", modelPath, `{"model":`+llm+`,"is_available":false}`, 200, &m)
	call(t, r, "PUT", modelPath, `{"model":`+llm+`}`, 200, &m)
	var filtered []core_provider.CoreProvider
	call(t, r, "GET", providers+"?model_type=llm", "", 200, &filtered)
	if len(filtered) != 0 {
		t.Fatal("disabled model was selectable")
	}
	if m.IsAvailable {
		t.Fatal("missing availability re-enabled disabled model")
	}
	call(t, r, "PUT", modelPath, `{"model":`+llm+`,"is_available":true}`, 200, &m)
	call(t, r, "PUT", modelPath, `{"model":`+llm+`}`, 200, &m)
	if !m.IsAvailable {
		t.Fatal("missing availability disabled active model")
	}
	call(t, r, "PUT", path, payload("openai-responses", host, define.DisplayHidden, ""), 422, nil)
	call(t, r, "PUT", path, payload("openai", host+"/", define.DisplayHidden, ""), 200, &p)
	address, key, err := svc.ResolveWorkspaceProviderRuntimeByID(p.WorkspaceId, p.ID, "llm")
	if err != nil || address != host || key != "fixture-key" {
		t.Fatal("hidden credential did not round-trip")
	}
	call(t, r, "PUT", path, payload("anthropic", host, "new-fixture-key", `,"is_available":false`), 200, &p)
	call(t, r, "PUT", path, payload("anthropic", host, define.DisplayHidden, ""), 200, &p)
	call(t, r, "GET", providers+"?model_type=llm", "", 200, &filtered)
	if len(filtered) != 0 {
		t.Fatal("disabled provider was selectable")
	}
	if p.IsAvailable || p.ProviderName != "anthropic" {
		t.Fatal("provider update lost protocol or availability")
	}
	if _, _, err := svc.ResolveWorkspaceProviderRuntimeByID(p.WorkspaceId, p.ID, "llm"); err == nil {
		t.Fatal("disabled provider remained usable")
	}
	call(t, r, "PUT", path, payload("anthropic", host, define.DisplayHidden, `,"is_available":true`), 200, &p)
	_, key, err = svc.ResolveWorkspaceProviderRuntimeByID(p.WorkspaceId, p.ID, "llm")
	if err != nil || key != "new-fixture-key" {
		t.Fatal("new credential was not saved")
	}
	if _, key, err := svc.ResolveWorkspaceProviderRuntimeByID(p.WorkspaceId, p.ID, "text-embedding"); err == nil || key != "" {
		t.Fatal("embedding runtime must not use a chat-only credential")
	}
	call(t, r, "PUT", modelPath, `{"model":`+embedding+`}`, 422, nil)
	var second core_provider.CoreProvider
	call(t, r, "POST", providers, payload("gemini", host, "fixture-key", ""), 201, &second)
	call(t, r, "PUT", providers+"/"+second.ID+"/models/"+m.ID, `{"ProviderId":"`+p.ID+`","model":`+llm+`}`, 422, nil)
	call(t, r, "DELETE", otherProviders+"/"+p.ID, "", 422, nil)
	call(t, r, "PUT", modelPath, `{"model":{"model_name":"vendor/model","model_type":"llm"}}`, 200, nil)
	call(t, r, "PUT", path, payload("gemini", host, "new-fixture-key", ""), 422, nil)
	call(t, r, "DELETE", path, "", 200, nil)
	var count int64
	if err := database.DB.Model(&m).Where("provider_id = ?", p.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("provider removal left orphaned models")
	}
}
