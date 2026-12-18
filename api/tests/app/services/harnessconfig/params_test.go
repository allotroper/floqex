package harnessconfig_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
)

func TestRoleModelParams(t *testing.T) {
	db, scope, draft := setup(t)
	request := harnessHTTP(t)
	path := "/apps/" + scope.AppID + "/harness/draft"
	if strings.Contains(request("GET", path, nil, 200, nil), "model_params") {
		t.Fatal("blank draft acquired model overrides")
	}
	payload := func(c cfg.Config) map[string]any {
		t.Helper()
		data, err := json.Marshal(c)
		var body map[string]any
		if err != nil || json.Unmarshal(data, &body) != nil {
			t.Fatal("invalid draft")
		}
		return body
	}
	body := payload(configured(draft))
	root := body["root_role"].(map[string]any)
	child := body["roles"].([]any)[0].(map[string]any)
	for _, tc := range []struct {
		key    string
		value  any
		status int
	}{
		{"temperature", -0.01, 422}, {"temperature", 1.00000001, 422},
		{"top_p", -1, 422}, {"top_p", 1.1, 422},
		{"max_tokens", 0, 422}, {"max_tokens", -1, 422}, {"max_tokens", 128001, 422},
		{"max_tokens", 1.5, 400}, {"temperature", "1", 400},
		{"enable_thinking", 1, 400}, {"secret_key", "untrusted", 400},
	} {
		child["model_params"] = map[string]any{tc.key: tc.value}
		request("PUT", path, body, tc.status, nil)
	}
	rootParams := map[string]any{"temperature": 0.0, "top_p": 1.0, "max_tokens": 128000.0, "enable_thinking": true}
	childParams := map[string]any{"temperature": 1.0, "top_p": 0.0, "max_tokens": 1.0, "enable_thinking": false}
	root["model_params"], child["model_params"] = rootParams, childParams
	request("PUT", path, body, 200, nil)
	var read cfg.Config
	request("GET", path, nil, 200, &read)
	check := func(c cfg.Config) {
		t.Helper()
		b := payload(c)
		if !reflect.DeepEqual(b["root_role"].(map[string]any)["model_params"], rootParams) ||
			!reflect.DeepEqual(b["roles"].([]any)[0].(map[string]any)["model_params"], childParams) {
			t.Fatal("role settings changed or explicit zeros disappeared")
		}
	}
	check(read)
	request("POST", "/apps/"+scope.AppID+"/release", map[string]any{"draft_revision": read.Revision}, 200, nil)
	body["revision"] = read.Revision
	delete(root, "model_params")
	child["model_params"] = map[string]any{}
	if strings.Contains(request("PUT", path, body, 200, nil), "model_params") ||
		strings.Contains(request("GET", path, nil, 200, nil), "model_params") {
		t.Fatal("cleared settings were retained")
	}
	published, _, err := cfg.Published(db, scope)
	if err != nil {
		t.Fatal(err)
	}
	check(published)
}
