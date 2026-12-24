package provider_test

import (
	"testing"

	"github.com/allotroper/floqex/api/app/models/core_provider"
	svc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/database"
)

func TestModelVisionCapability(t *testing.T) {
	r := setup(t)
	var p core_provider.CoreProvider
	call(t, r, "POST", providers, payload("openai", host, "fixture-key", `,"models":[{"model_name":"sample","model_type":"llm","supports_vision":true}]`), 201, &p)
	if len(p.Models) != 1 || !p.Models[0].SupportsVision || p.Models[0].ConfigsData["supports_vision"] != true {
		t.Fatal("provider creation discarded model vision capability")
	}
	m := p.Models[0]
	path := providers + "/" + p.ID + "/models"
	route := path + "/" + m.ID
	check := func(want bool) {
		t.Helper()
		var all []core_provider.CoreProvider
		call(t, r, "GET", providers+"?model_type=llm", "", 200, &all)
		if len(all) != 1 || len(all[0].Models) != 1 || all[0].Models[0].SupportsVision != want || all[0].Models[0].ConfigsData["supports_vision"] != want {
			t.Fatalf("expected stored supports_vision=%v", want)
		}
		if ok, err := svc.SupportsVision(database.DB, p.WorkspaceId, p.ID, m.ID); err != nil || ok != want {
			t.Fatalf("wrong runtime capability: %v, %v", ok, err)
		}
	}
	check(true)
	if err := database.DB.Table("core_provider_models").Where("id=?", m.ID).Update("configs", []byte(`{"supports_vision":true,"max_tokens":1234}`)).Error; err != nil {
		t.Fatal(err)
	}
	call(t, r, "PUT", route, `{"model":`+llm+`}`, 200, nil)
	check(true)
	call(t, r, "PUT", route, `{"model":{"model_name":"sample","model_type":"llm","supports_vision":false}}`, 200, nil)
	check(false)
	call(t, r, "PUT", route, `{"model":{"supports_vision":true}}`, 200, &m)
	if m.ConfigsData["max_tokens"] != float64(1234) || !m.SupportsVision {
		t.Fatal("toggling vision lost existing model defaults")
	}
	for _, invalid := range []string{"null", "1", `"false"`} {
		call(t, r, "PUT", route, `{"model":{"model_name":"sample","model_type":"llm","supports_vision":`+invalid+`}}`, 422, nil)
	}
	call(t, r, "PUT", route, `{"model":{"supports_vision":false,"SUPPORTS_VISION":true}}`, 422, nil)
	check(true)
	call(t, r, "POST", path, `{"model":{"model_name":"vec","model_type":"text-embedding","supports_vision":true}}`, 422, nil)
	call(t, r, "POST", path, `{"model":{"model_name":"other","model_type":"llm","supports_vision":true}}`, 201, &m)
	if m.ConfigsData["supports_vision"] != true {
		t.Fatal("adding a model discarded vision capability")
	}
	if ok, _ := svc.SupportsVision(database.DB, "100000000000002", p.ID, m.ID); ok {
		t.Fatal("capability resolved across workspaces")
	}
	call(t, r, "PUT", path+"/"+m.ID, `{"model":{"model_name":"other","model_type":"llm"},"is_available":false}`, 200, nil)
	if ok, _ := svc.SupportsVision(database.DB, p.WorkspaceId, p.ID, m.ID); ok {
		t.Fatal("disabled model reported image support")
	}
}
