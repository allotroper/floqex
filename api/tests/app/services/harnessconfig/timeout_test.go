package harnessconfig_test

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
)

func TestHarnessRoleTimeoutConfig(t *testing.T) {
	db, scope, draft := setup(t)
	request := harnessHTTP(t)
	path := "/apps/" + scope.AppID + "/harness/draft"
	draft = configured(draft)
	maxSeconds := int64(math.MaxInt64) / int64(time.Second)
	draft.RootRole.TimeoutSeconds = maxSeconds
	draft.Roles[0].TimeoutSeconds = 120
	var saved cfg.Config
	request("PUT", path, draft, 200, &saved)
	var read cfg.Config
	request("GET", path, nil, 200, &read)
	if read.RootRole.TimeoutSeconds != maxSeconds || read.Roles[0].TimeoutSeconds != 120 || read.Revision != saved.Revision {
		t.Fatal("lost saved timeouts")
	}
	request("POST", "/apps/"+scope.AppID+"/release", map[string]any{"draft_revision": read.Revision}, 200, nil)

	// The draft revision must remain usable after all rejected writes.
	read.RootRole.TimeoutSeconds = -1
	request("PUT", path, read, 422, nil)
	read.RootRole.TimeoutSeconds = 0
	read.Roles[0].TimeoutSeconds = maxSeconds + 1
	request("PUT", path, read, 422, nil)
	raw, err := json.Marshal(read)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err = json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	role := payload["roles"].([]any)[0].(map[string]any)
	role["timeout_seconds"] = 0.5
	request("PUT", path, payload, 400, nil)
	role["timeout_seconds"] = "5"
	request("PUT", path, payload, 400, nil)

	// Explicit zero and omission both clear the draft, never the pinned release.
	role["timeout_seconds"] = 0
	var cleared cfg.Config
	request("PUT", path, payload, 200, &cleared)
	debug, err := cfg.Debug(db, scope, cleared.Revision)
	if err != nil || debug.RootRole.TimeoutSeconds != 0 || debug.Roles[0].TimeoutSeconds != 0 {
		t.Fatal("clearing timeout did not persist", err)
	}
	published, _, err := cfg.Published(db, scope)
	if err != nil || published.RootRole.TimeoutSeconds != maxSeconds || published.Roles[0].TimeoutSeconds != 120 {
		t.Fatal("editing draft changed a published timeout", err)
	}
}
