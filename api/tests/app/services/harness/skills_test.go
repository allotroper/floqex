package harness_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	cfg "github.com/allotroper/floqex/api/app/services/harnessconfig"
	"github.com/allotroper/floqex/api/app/services/mcp"
	"github.com/allotroper/floqex/api/app/services/skills"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/sandbox"
	"github.com/allotroper/floqex/api/tests/internal/skillstore"
	"gorm.io/gorm"
)

func skillTeam(t *testing.T) (context.Context, *gorm.DB, cfg.Config) {
	ctx := skillstore.NewContext(t.Context())
	db := database(t).WithContext(ctx)
	if err := db.Exec("UPDATE workspace_has_users SET role=CASE WHEN user_id=20 THEN 'owner' ELSE 'member' END").Error; err != nil {
		t.Fatal(err)
	}
	return ctx, db, setupTeam(t, db)
}

func publishedSkill(t *testing.T, db *gorm.DB, scope string) skills.Skill {
	uid := member.UserID
	if scope == "workspace" {
		uid = owner.UserID
	}
	row, err := skills.MemberLibrary(db, "10", uid).Create(scope, skills.Content{Name: "格式", Description: "根据规则排版", Body: "private-skill-instructions", Files: map[string]string{
		"references/template.txt": "private-template",
		"scripts/summary.py":      "def main(args): return args",
		"scripts/other.py":        "def main(args): return {}",
	}})
	if err != nil {
		t.Fatal(err)
	}
	row, err = skills.MemberLibrary(db, "10", uid).Publish(row.ID, row.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func runSkills(t *testing.T, ctx context.Context, s *harness.Service, count int) {
	t.Helper()
	for i := range count {
		if ok, err := worker(s, "skills").Once(ctx); !ok || err != nil {
			t.Fatalf("step %d: %t %v", i, ok, err)
		}
	}
}
func hasTool(req llm.Request, name string) bool {
	return slices.ContainsFunc(req.Tools, func(tool llm.Tool) bool { return tool.Name == name })
}

func TestHarnessSkillLoading(t *testing.T) {
	ctx, db, c := skillTeam(t)
	row := publishedSkill(t, db, "workspace")
	c.RootRole.SkillBindings = []skills.Binding{{SkillID: row.ID, FollowLatest: true}, {SkillID: "1001", VersionID: "100101", Mode: "always"}}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if !strings.Contains(req.Query, "验收条件") || !strings.Contains(req.Query, row.Description) || strings.Contains(req.Query, "private-skill-instructions") {
			t.Errorf("wrong loading mode")
		}
		switch len(req.History) {
		case 0:
			if !hasTool(req, "load_skill") || hasTool(req, "read_skill_file") || hasTool(req, "run_skill_script") {
				t.Error("file tools advertised before load")
			}
			return llm.Turn{Calls: []llm.Call{call("load", "load_skill", `{"skill_id":"`+row.ID+`"}`)}}, nil
		case 1:
			if !hasTool(req, "read_skill_file") || !strings.Contains(req.History[0].Results[0], "private-skill-instructions") || strings.Contains(req.History[0].Results[0], "private-template") {
				t.Error("missing body or exposed files")
			}
			return llm.Turn{Calls: []llm.Call{call("read", "read_skill_file", `{"skill_id":"`+row.ID+`","path":"references/template.txt"}`)}}, nil
		default:
			if !strings.Contains(req.History[1].Results[0], "private-template") {
				t.Error("missing reference")
			}
			return llm.Turn{Text: "ok"}, nil
		}
	})
	run, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "first", Query: "format"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := skills.MemberLibrary(db, "10", "20").Save(row.ID, row.Revision, skills.Content{Name: "second", Description: "changed", Body: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := skills.MemberLibrary(db, "10", "20").Publish(row.ID, next.Revision); err != nil {
		t.Fatal(err)
	}
	runSkills(t, ctx, s, 5)
	v := snapshot(t, s, member, run.RunID)
	raw, _ := json.Marshal(v)
	if v.Status != harness.Succeeded || len(v.Steps) != 5 || v.Steps[1].SkillName != row.Name || strings.Contains(string(raw), "private-") {
		t.Fatalf("wrong result or leak %s", raw)
	}
	c.RootRole.SkillBindings = nil
	if _, err := cfg.Save(db, owner, c); !errors.Is(err, cfg.ErrInvalid) {
		t.Fatal("old client lost bindings", err)
	}
}

func TestHarnessSkillDraft(t *testing.T) {
	ctx, db, c := skillTeam(t)
	c.RootRole.AllowSkillDrafts = true
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) > 0 {
			return llm.Turn{Text: "done"}, nil
		}
		if !hasTool(req, "create_skill_draft") {
			t.Error("missing draft tool")
		}
		return llm.Turn{Calls: []llm.Call{call("draft", "create_skill_draft", `{"name":"我的排版","description":"说明","body":"private-draft"}`)}}, nil
	})
	in := harness.Submission{Query: "save", RequestID: "draft"}
	r, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
	if err != nil {
		t.Fatal(err)
	}
	runSkills(t, ctx, s, 3)
	v := snapshot(t, s, member, r.RunID)
	if v.Status != harness.Succeeded || len(v.Steps) != 3 || v.Steps[1].DraftID == "" {
		t.Fatal(v)
	}
	id := v.Steps[1].DraftID
	detail, err := skills.MemberLibrary(db, "10", "21").Get(id)
	if err != nil || detail.Skill.Enabled || detail.Draft == nil || detail.Draft.Body != "private-draft" || detail.Skill.Source != "agent" || detail.Published != nil {
		t.Fatal("invalid draft", err)
	}
	if _, err := skills.MemberLibrary(db, "10", "20").Get(id); !errors.Is(err, skills.ErrDenied) {
		t.Fatal("app owner saw draft", err)
	}
	if _, err := skills.Inspect(db, "10", "21", []skills.Binding{{SkillID: id, FollowLatest: true}}, true); err == nil {
		t.Fatal("draft used without approval")
	}
	if again, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); err != nil || again.Steps[1].DraftID != id {
		t.Fatal("duplicate draft", err)
	}
}

func TestHarnessPersonalSkillScopes(t *testing.T) {
	for _, scope := range []string{"", "conversation", "app"} {
		t.Run(scope+"Scope", func(t *testing.T) {
			ctx, db, c := skillTeam(t)
			row := publishedSkill(t, db, "personal")
			c.RootRole.SkillBindings = []skills.Binding{{SkillID: row.ID, VersionID: row.VersionID}}
			if _, err := cfg.Save(db, owner, c); err == nil {
				t.Fatal("personal skill in shared app")
			}
			c.RootRole.SkillBindings = nil
			c = save(t, db, owner, c)
			publish(t, db, owner, c)
			want := true
			s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
				if strings.Contains(req.Query, "private-skill-instructions") != want {
					t.Errorf("incorrect inheritance, wanted %t", want)
				}
				return llm.Turn{Text: "done"}, nil
			})
			in := harness.Submission{RequestID: "once", Query: "test", PersonalSkills: []harness.Selection{{SkillID: row.ID, VersionID: row.VersionID, Scope: scope}}}
			if _, err := s.SubmitAgent(ctx, owner, model.OriginPlaza, in); err == nil {
				t.Fatal("cross-user submission")
			}
			first, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in)
			if err != nil {
				t.Fatal(err)
			}
			runSkills(t, ctx, s, 1)
			in.PersonalSkills = nil
			if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, harness.ErrConflict) {
				t.Fatal("idempotency lost selection", err)
			}
			for _, turn := range []struct {
				key, conversation string
				skip, expected    bool
			}{
				{"skip", first.ConversationID, true, false}, {"next", first.ConversationID, false, scope != ""}, {"fresh", "", false, scope == "app"},
			} {
				want = turn.expected
				in = harness.Submission{RequestID: turn.key, Query: "test", ConversationID: turn.conversation}
				if turn.skip {
					in.ExcludedSkills = []string{row.ID}
				}
				if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); err != nil {
					t.Fatal(err)
				}
				runSkills(t, ctx, s, 1)
			}
			if _, err := s.SkillGrants(ctx, owner, first.ConversationID); !errors.Is(err, harness.ErrDenied) {
				t.Fatal("foreign conversation", err)
			}
			grants, err := s.SkillGrants(ctx, member, first.ConversationID)
			if err != nil {
				t.Fatal(err)
			}
			if scope == "" {
				if len(grants) != 0 {
					t.Fatal("task persisted")
				}
				return
			}
			if len(grants) != 1 {
				t.Fatal(grants)
			}
			pending, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "pending", Query: "again", ConversationID: first.ConversationID})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.RevokeSkillGrant(ctx, owner, grants[0].ID); !errors.Is(err, harness.ErrDenied) {
				t.Fatal("cross-user revoke", err)
			}
			if err := s.RevokeSkillGrant(ctx, member, grants[0].ID); err != nil {
				t.Fatal(err)
			}
			if _, err := worker(s, "revoked").Once(ctx); !errors.Is(err, harness.ErrDenied) {
				t.Fatal("grants not rechecked", err)
			}
			if snapshot(t, s, member, pending.RunID).Status != harness.Failed {
				t.Fatal("revoked run did not stop")
			}
		})
	}
}

type scriptSandbox struct{ calls int }

func (r *scriptSandbox) Run(_ context.Context, req sandbox.Request) (sandbox.Result, error) {
	if req.Code != "def main(args): return args" || string(req.ArgsJSON) != `{"number":7}` {
		return sandbox.Result{}, sandbox.ErrInvalidRequest
	}
	r.calls++
	return sandbox.Result{ResultJSON: json.RawMessage(`{"value":7}`)}, nil
}

func TestHarnessSkillScripts(t *testing.T) {
	ctx, db, c := skillTeam(t)
	exerciseScripts(t, ctx, db, c)
}

func exerciseScripts(t *testing.T, ctx context.Context, db *gorm.DB, c cfg.Config) {
	t.Helper()
	stub := &scriptSandbox{}
	ctx = sandbox.WithRunner(ctx, stub)
	row := publishedSkill(t, db, "personal")
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	path := "scripts/summary.py"
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if len(req.History) > 0 {
			if req.History[0].Results[0] != `{"value":7}` {
				t.Error("lost result")
			}
			return llm.Turn{Text: "ok"}, nil
		}
		if !hasTool(req, "run_skill_script") {
			t.Error("no script tool")
		}
		return llm.Turn{Calls: []llm.Call{call("py", "run_skill_script", `{"skill_id":"`+row.ID+`","path":"`+path+`","args":{"number":7}}`)}}, nil
	})
	start := func(key string) harness.RunView {
		v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: key, Query: "run", PersonalSkills: []harness.Selection{{SkillID: row.ID, VersionID: row.VersionID, Scope: "app"}}})
		if err != nil {
			t.Fatal(err)
		}
		runSkills(t, ctx, s, 1)
		return snapshot(t, s, member, v.RunID)
	}
	first := start("one")
	if first.Status != harness.WaitingApproval || stub.calls != 0 || first.Steps[1].SkillPath != path {
		t.Fatal("script called before approval", first)
	}
	decision := harness.Decision{CommandID: "a", Decision: "approve", Remember: true, ExpectedRevision: 1}
	id := first.Steps[1].ApprovalID
	if _, err := s.Decide(ctx, "10", "20", id, decision); !errors.Is(err, harness.ErrDenied) {
		t.Fatal("admin granted personal permission", err)
	}
	if _, err := s.Decide(ctx, "10", "21", id, decision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(ctx, "10", "21", id, decision); err != nil {
		t.Fatal("not idempotent", err)
	}
	runSkills(t, ctx, s, 2)
	if stub.calls != 1 || snapshot(t, s, member, first.RunID).Status != harness.Succeeded {
		t.Fatal("approved script not invoked once")
	}
	if start("two").Status != harness.Queued {
		t.Fatal("permission forgotten")
	}
	runSkills(t, ctx, s, 2)
	path = "scripts/other.py"
	other := start("other")
	if other.Status != harness.WaitingApproval {
		t.Fatal("approved another path")
	}
	if _, err := s.Decide(ctx, "10", "21", other.Steps[1].ApprovalID, harness.Decision{CommandID: "no", Decision: "reject", ExpectedRevision: 1}); err != nil {
		t.Fatal(err)
	}
	path = "scripts/summary.py"
	if start("three").Status != harness.Queued {
		t.Fatal("not remembered")
	}
	if err := s.RevokeSkillScripts(ctx, "10", "21", row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := worker(s, "revoked").Once(ctx); !errors.Is(err, harness.ErrDenied) || stub.calls != 2 {
		t.Fatal("executed after revocation", err)
	}
	if start("four").Status != harness.WaitingApproval {
		t.Fatal("revoke ignored")
	}
}

func TestHarnessSkillDeniedBatch(t *testing.T) {
	ctx, db, c := skillTeam(t)
	c.RootRole.AllowSkillDrafts = true
	c = save(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		return llm.Turn{Calls: []llm.Call{
			call("one", "create_skill_draft", `{"name":"draft","description":"desc","body":"private"}`),
			call("two", "run_skill_script", `{"skill_id":"1001","path":"scripts/fake.py","args":{}}`),
		}}, nil
	})
	run := debug(t, s, c)
	if _, err := worker(s, "invalid").Once(ctx); err == nil {
		t.Fatal("illegal script permitted")
	}
	if v := snapshot(t, s, owner, run.RunID); len(v.Steps) != 1 || v.Status != harness.Failed {
		t.Fatal("invalid batch scheduled")
	}
	rows, err := skills.MemberLibrary(db, "10", "20").List()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows.Skills {
		if row.Source == "agent" {
			t.Fatal("partial draft")
		}
	}
}

func TestHarnessSkillGrantSnapshot(t *testing.T) {
	ctx, db, c := skillTeam(t)
	row := publishedSkill(t, db, "personal")
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	want := true
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if strings.Contains(req.Query, "private-skill-instructions") != want {
			t.Error("stale grant applied")
		}
		return llm.Turn{Text: "done"}, nil
	})
	in := harness.Submission{RequestID: "create", Query: "test", ExpectedGrants: &[]string{}, PersonalSkills: []harness.Selection{{SkillID: row.ID, VersionID: row.VersionID, Scope: "app"}}}
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); err != nil {
		t.Fatal(err)
	}
	runSkills(t, ctx, s, 1)
	in.PersonalSkills = nil
	in.RequestID = "second-tab"
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); !errors.Is(err, harness.ErrConflict) {
		t.Fatal("accepted new unseen grant", err)
	}
	want = false
	in.ExpectedGrants = nil
	in.SkipPersonal = true
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, in); err != nil {
		t.Fatal(err)
	}
	runSkills(t, ctx, s, 1)
}

func TestHarnessSkillSandboxDisabled(t *testing.T) {
	for _, scope := range []string{skills.Workspace, skills.Builtin} {
		t.Run(scope, func(t *testing.T) { testSkillSandboxDisabled(t, scope) })
	}
}

func testSkillSandboxDisabled(t *testing.T, scope string) {
	ctx, db, c := skillTeam(t)
	var row skills.Skill
	if scope == skills.Builtin {
		lib := skills.SystemLibrary(db)
		draft, err := lib.Create("", skills.Content{Name: "check", Description: "check script", Body: "check", Files: map[string]string{"scripts/summary.py": "def main(args): return args"}})
		if err != nil {
			t.Fatal(err)
		}
		row, err = lib.Publish(draft.ID, draft.Revision)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		row = publishedSkill(t, db, scope)
	}
	c.RootRole.SkillBindings = []skills.Binding{{SkillID: row.ID, VersionID: row.VersionID, Mode: "always"}}
	c = save(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		return llm.Turn{Calls: []llm.Call{call("py", "run_skill_script", `{"skill_id":"`+row.ID+`","path":"scripts/summary.py","args":{}}`)}}, nil
	})
	run := debug(t, s, c)
	runSkills(t, ctx, s, 1)
	v := snapshot(t, s, owner, run.RunID)
	if v.Status != harness.WaitingApproval || v.Steps[1].SkillScope != scope {
		t.Fatal(v)
	}
	decision := harness.Decision{CommandID: "script", Decision: "approve", ExpectedRevision: 1, Remember: true}
	if _, err := s.Decide(ctx, "10", "20", v.Steps[1].ApprovalID, decision); !errors.Is(err, harness.ErrInvalid) {
		t.Fatal("remember granted for shared skill", scope, err)
	}
	decision.Remember = false
	if _, err := s.Decide(ctx, "10", "20", v.Steps[1].ApprovalID, decision); err != nil {
		t.Fatal(err)
	}
	if _, err := worker(s, "unconfigured").Once(sandbox.WithRunner(ctx, nil)); !errors.Is(err, sandbox.ErrUnavailable) {
		t.Fatalf("script did not fail closed: %v", err)
	}
	if got := snapshot(t, s, owner, run.RunID); got.Status != harness.Failed || got.ErrorCode != "sandbox_unavailable" {
		t.Fatal(got)
	}
}

func TestHarnessSkillToolRequirements(t *testing.T) {
	f := newTools(t, database(t))
	ctx := skillstore.NewContext(f.ctx)
	db := f.db.WithContext(ctx)
	required := f.bindings["lookup"]
	row, err := skills.MemberLibrary(db, "10", "20").Create(skills.Workspace, skills.Content{Name: "核对资料", Description: "按素材核对", Body: "first check uploaded materials", RequiredToolIDs: []string{required.ToolID}})
	if err != nil {
		t.Fatal(err)
	}
	row, err = skills.MemberLibrary(db, "10", "20").Publish(row.ID, row.Revision)
	if err != nil {
		t.Fatal(err)
	}
	c := f.config
	c.RootRole.SkillBindings = []skills.Binding{{SkillID: row.ID, VersionID: row.VersionID}}
	c = save(t, db, owner, c)
	if _, err = cfg.Publish(db, owner, c.Revision); !errors.Is(err, cfg.ErrSkillDependency) {
		t.Fatalf("unbound tool accepted: %v", err)
	}
	c.RootRole.MCPBindings = []mcp.Binding{required}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	s := agentService(t, db, func(req llm.Request) (llm.Turn, error) {
		if !hasTool(req, "load_skill") || !hasTool(req, "mcp_"+required.ToolID) {
			t.Error("approved dependency missing")
		}
		return llm.Turn{Text: "done"}, nil
	})
	if _, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "deps", Query: "test"}); err != nil {
		t.Fatal(err)
	}
	runSkills(t, ctx, s, 1)
}
