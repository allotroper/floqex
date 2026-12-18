package harness_test

import (
	"errors"
	"reflect"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
)

func TestAgentModelParams(t *testing.T) {
	db := database(t)
	c := team(setupTeam(t, db))
	c.RootRole.ModelParams = cfg.ModelParams{Temperature: new(0.0), TopP: new(1.0), MaxTokens: new(1024), EnableThinking: new(true)}
	// The local reviewer borrows the root's model IDs, but has its own settings.
	c.Roles[0].ModelParams = cfg.ModelParams{TopP: new(0.0), EnableThinking: new(false)}
	c.Roles[0].AllowTemporary = true
	target := model.Scope{WorkspaceID: "10", AppID: "31", UserID: "21"}
	ref := initTeam(t, db, target)
	ref.RootRole.Prompt = "published"
	ref.RootRole.ModelParams = cfg.ModelParams{MaxTokens: new(256)}
	ref = save(t, db, target, ref)
	publish(t, db, target, ref)
	c.Roles = append(c.Roles, cfg.Role{ID: "alias", Name: "alias", AppID: target.AppID, FollowLatest: true,
		ModelParams: cfg.ModelParams{EnableThinking: new(false)}})
	c.Delegations = append(c.Delegations, cfg.Delegation{From: "root", To: "alias"})
	if _, err := cfg.Save(db, owner, c); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("alias accepted a model override", err)
	}
	if _, _, err := cfg.Resolve(db, owner, c.Roles[1]); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("resolved an alias with extra overrides", err)
	}
	c.Roles[1].ModelParams = cfg.ModelParams{}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	want := map[string]base.ChatParams{
		"private prompt": {Temperature: new(float32(0)), TopP: new(float32(1)), MaxTokens: 1024, EnableThinking: true},
		"sub":            {TopP: new(float32(0))},
		"temporary":      {TopP: new(float32(0))},
		"published":      {MaxTokens: 256},
	}
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if expected, ok := want[req.System]; !ok || !reflect.DeepEqual(req.ModelParams, expected) {
			t.Errorf("wrong model parameters for %q: %+v", req.System, req.ModelParams)
		}
		if len(req.History) == 0 {
			switch req.System {
			case "private prompt":
				return llm.Turn{Calls: []llm.Call{delegate("a", "reviewer", "local"), delegate("b", "alias", "external")}}, nil
			case "sub":
				return llm.Turn{Calls: []llm.Call{call("temp", "create_assistant", `{"name":"helper","prompt":"temporary","task":"task"}`)}}, nil
			}
		}
		return llm.Turn{Text: "ok"}, nil
	})
	v, err := s.SubmitAgent(t.Context(), member, model.OriginPlaza, harness.Submission{RequestID: "role-settings", Query: "start"})
	if err != nil {
		t.Fatal(err)
	}
	// A later release must not change the pinned settings of the running alias.
	ref.RootRole.ModelParams = cfg.ModelParams{}
	publish(t, db, target, save(t, db, target, ref))
	for range 6 {
		runStep(t, worker(s, "params"))
	}
	if got := snapshot(t, s, member, v.RunID); got.Status != harness.Succeeded || got.Answer != "ok" {
		t.Fatal(got.Status, got.ErrorCode)
	}
}
