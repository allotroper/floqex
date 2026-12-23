package harnessconfig_test

import (
	"errors"
	"maps"
	"math"
	"net/http"
	"testing"

	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
)

func TestHarnessWorkflowLayout(t *testing.T) {
	db, s, d := setupWorkflow(t)
	d.Layout["root"] = cfg.Position{X: 10, Y: 20}
	d.Layout["research"] = cfg.Position{X: 900, Y: 15}
	// Existing drafts with only role positions must still run.
	saved, err := cfg.Save(db, s, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cfg.Publish(db, s, saved.Revision); err != nil {
		t.Fatal(err)
	}

	shared := binding("shared", "tool")
	shared.RoleIDs = []string{"research"}
	saved.Workflows = cfg.WorkflowSet{
		Pre: []cfg.WorkflowBinding{binding("start", "context")}, Post: []cfg.WorkflowBinding{binding("finish", "keep")},
		Tools: []cfg.WorkflowBinding{shared}, Manual: []cfg.WorkflowBinding{binding("menu", "agent")},
	}
	// Internal IDs can match a terminal or role without sharing a position.
	saved.Workflows.Pre[0].PublicID = new("intake")
	saved.RootRole.Workflows.Pre = []cfg.WorkflowBinding{binding("root", "reference")}
	saved.RootRole.Workflows.Pre[0].PublicID = new("references")
	saved.RootRole.Workflows.Tools = []cfg.WorkflowBinding{binding("local", "tool")}
	saved.Roles[0].Workflows.Post = []cfg.WorkflowBinding{binding("verify", "keep")}
	saved.Delegations[0].Workflows = handoffChain()
	for i, id := range []string{"start", "finish", "menu", "shared", "root", "local", "verify", "one", "two"} {
		saved.Layout["binding:"+id] = cfg.Position{X: 64 * float64(i), Y: 3.5}
	}
	saved.Layout["terminal:start"] = cfg.Position{X: -165, Y: 73.5}
	saved.Layout["terminal:end"] = cfg.Position{X: 1536, Y: -24}
	call := harnessHTTP(t)
	path := "/apps/" + s.AppID + "/harness/draft"
	var reloaded cfg.Config
	call("PUT", path, saved, http.StatusOK, nil)
	call("GET", path, nil, http.StatusOK, &reloaded)
	if !maps.Equal(reloaded.Layout, saved.Layout) {
		t.Fatalf("workflow coordinates changed after reload: %+v", reloaded.Layout)
	}
	if _, err = cfg.Publish(db, s, reloaded.Revision); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"missing", "binding:missing", "binding:", "one", "role:root", "binding:801",
		"terminal:", "terminal:root", "terminal:end:extra", "start", "end"} {
		invalid := reloaded
		invalid.Layout = maps.Clone(reloaded.Layout)
		invalid.Layout[key] = cfg.Position{}
		call("PUT", path, invalid, http.StatusUnprocessableEntity, nil)
	}
	stale := reloaded
	stale.Delegations = []cfg.Delegation{{From: "root", To: "research", Workflows: []cfg.WorkflowBinding{}}}
	call("PUT", path, stale, http.StatusUnprocessableEntity, nil)
	for _, key := range []string{"root", "binding:one", "terminal:start", "terminal:end"} {
		for _, point := range []cfg.Position{{X: math.NaN()}, {Y: math.Inf(1)}, {X: math.Inf(-1)}} {
			invalid := reloaded
			invalid.Layout = maps.Clone(reloaded.Layout)
			invalid.Layout[key] = point
			if _, err = cfg.Save(db, s, invalid); !errors.Is(err, cfg.ErrInvalid) {
				t.Fatalf("accepted invalid point %v on %s: %v", point, key, err)
			}
		}
	}
	// The last shared member gets an independent tool. Its obsolete shared
	// card is removed by the server, without mutating the caller's map.
	reloaded.Roles[0].Workflows.Tools = []cfg.WorkflowBinding{binding("independent", "tool")}
	reloaded.Layout["binding:independent"] = cfg.Position{X: 190, Y: 900}
	next, err := cfg.Save(db, s, reloaded)
	if err != nil || len(next.Workflows.Tools) != 0 {
		t.Fatalf("shared grant retained: %v", err)
	}
	want := maps.Clone(saved.Layout)
	delete(want, "binding:shared")
	want["binding:independent"] = cfg.Position{X: 190, Y: 900}
	if _, present := reloaded.Layout["binding:shared"]; !present || !maps.Equal(next.Layout, want) {
		t.Fatalf("unexpected positions after grant removal: %+v", next.Layout)
	}
	published, _, err := cfg.Published(db, s)
	if err != nil || !maps.Equal(published.Layout, saved.Layout) {
		t.Fatalf("independent draft changed published positions: %v", err)
	}
	if _, err = cfg.Publish(db, s, next.Revision); err != nil {
		t.Fatal(err)
	}
}
