package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/models/plaza_chat_conversation"
	skillmodel "github.com/allotroper/floqex/api/app/models/skills"
	"github.com/allotroper/floqex/api/app/services/plaza"
	"github.com/allotroper/floqex/api/app/services/skills"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/workflow"
	"github.com/allotroper/floqex/api/library/snowflake"
	"github.com/allotroper/floqex/api/tests/internal/skillstore"
	"gorm.io/gorm"
)

type skillWorkflow struct {
	ctx  context.Context
	db   *gorm.DB
	app  core_app.CoreApp
	stub *inferenceStub
}

func setupSkillWorkflow(t *testing.T) skillWorkflow {
	t.Helper()
	stub := setupInference(t, "openai")
	prev := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = prev })
	ctx := skillstore.NewContext(t.Context())
	db := database.DB.WithContext(ctx)
	if err := db.AutoMigrate(
		&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{},
		&core_app_release.CoreAppRelease{}, &core_app_release.Version{},
		&skillmodel.Skill{}, &skillmodel.Version{}, &plaza_chat_conversation.PlazaChatConversation{},
	); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"CREATE TABLE users(id INTEGER PRIMARY KEY, disabled_at DATETIME, must_change_password BOOLEAN DEFAULT false)",
		"CREATE TABLE workspace_has_users(workspace_id INTEGER, user_id INTEGER, role TEXT)",
		"INSERT INTO users(id) VALUES(51),(52),(53)",
		"INSERT INTO workspace_has_users VALUES(42,51,'owner'),(42,52,'member'),(43,53,'owner')",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	owner := "51"
	app := core_app.CoreApp{BaseModel: models.BaseModel{ID: "50"}, WorkspaceId: "42", UserId: &owner, Mode: core_app.AppModeWorkflow}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	return skillWorkflow{ctx, db, app, stub}
}

func (f skillWorkflow) publish(t *testing.T, workspace, actor, scope, body string, prev skills.Skill) skills.Skill {
	t.Helper()
	c := skills.Content{Name: "校对", Description: "检查用词", Body: body, Files: map[string]string{"scripts/a.py": "raise Exception('script marker')", "references/r.md": "reference marker"}}
	var draft skills.Skill
	var err error
	if prev.ID == "" {
		draft, err = skills.MemberLibrary(f.db, workspace, actor).Create(scope, c)
	} else {
		draft, err = skills.MemberLibrary(f.db, workspace, actor).Save(prev.ID, prev.Revision, c)
	}
	if err != nil {
		t.Fatal(err)
	}
	published, err := skills.MemberLibrary(f.db, workspace, actor).Publish(draft.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return published
}

func skillGraph(t *testing.T, b ...skills.Binding) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return json.RawMessage(strings.Replace(fmt.Sprintf(llmGraph, "user"), `"slug":"llm"`, `"slug":"llm","user_id":"51","skill_bindings":`+string(raw), 1))
}

func (f skillWorkflow) checkPrompt(t *testing.T, graph *workflow.Graph, expected string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 3*time.Second)
	defer cancel()
	events := make(chan any, 32)
	res := workflow.RunGraph(ctx, *graph, workflow.RunOption{CancelOnFirstError: true}, events)
	if res.Err != nil || len(f.stub.calls) != 1 {
		t.Fatalf("expected one inference request, got %d, err %v", len(f.stub.calls), res.Err)
	}
	req := <-f.stub.calls
	if req.UserPrompt != "user" || req.SystemPrompt != "system\n\n## 技能 · 校对\n"+expected {
		t.Fatalf("unexpected prompt, skill instructions not applied as isolated literal: %q", req.SystemPrompt)
	}
	for event := range events {
		encoded, err := json.Marshal(event)
		if err != nil || strings.Contains(string(encoded), expected) {
			t.Fatal("skill body leaked in workflow event")
		}
	}
}

func TestWorkflowSkillVersions(t *testing.T) {
	f := setupSkillWorkflow(t)
	const a = "approved-A {{aaaa1111.secret}}"
	const b = "approved-B"
	s := f.publish(t, "42", "51", skills.Workspace, a, skills.Skill{})
	fixed := skills.Binding{SkillID: s.ID, VersionID: s.VersionID, Mode: skills.Always}
	follow := skills.Binding{SkillID: s.ID, FollowLatest: true, Mode: skills.Always}
	if _, err := svc.SaveAppWorkflow(f.app, "51", skillGraph(t, fixed)); err != nil {
		t.Fatal(err)
	}
	first, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	if first.OverrideConfigs == nil || strings.Contains(string(*first.OverrideConfigs), a) || !strings.Contains(string(*first.OverrideConfigs), s.VersionID) {
		t.Fatal("release must store references without skill contents")
	}
	if _, err := svc.SaveAppWorkflow(f.app, "51", skillGraph(t, follow)); err != nil {
		t.Fatal(err)
	}
	debug := func() *workflow.Graph {
		draft, err := svc.GetAppWorkflow(f.app)
		if err != nil {
			t.Fatal(err)
		}
		g, err := draft.GraphData.Clone()
		if err != nil {
			t.Fatal(err)
		}
		if err := g.PrepareSkills(f.db, "42", "51"); err != nil {
			t.Fatal(err)
		}
		workflow.AssignGraphRunContext(g, workflow.RunContext{UserID: "51", WorkspaceID: "42", AppID: "50"})
		return g
	}
	before := debug()
	f.publish(t, "42", "51", skills.Workspace, b, s)
	f.checkPrompt(t, before, a)
	f.checkPrompt(t, debug(), b)
	run := func(release core_app_release.CoreAppRelease) *workflow.Graph {
		state, err := plaza.PrepareReleasedWorkflowForStream(release, "run", plaza.ReleasedWorkflowRunParams{
			UserID: "52", Query: "original", Inputs: json.RawMessage(`{"skill_bindings":[],"workspace_id":"43","user_id":"53"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return state.Graph
	}
	f.checkPrompt(t, run(first), a)
	next, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	f.checkPrompt(t, run(next), b)
}

func TestWorkflowSkillScope(t *testing.T) {
	f := setupSkillWorkflow(t)
	s := f.publish(t, "42", "51", skills.Workspace, "approved", skills.Skill{})
	personal := f.publish(t, "42", "51", skills.Personal, "personal", skills.Skill{})
	other := f.publish(t, "43", "53", skills.Workspace, "other", skills.Skill{})
	b := skills.Binding{SkillID: s.ID, VersionID: s.VersionID, Mode: skills.Always}
	if _, err := svc.SaveAppWorkflow(f.app, "51", skillGraph(t, b)); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []skills.Binding{
		{SkillID: other.ID, VersionID: other.VersionID, Mode: skills.Always},
		{SkillID: personal.ID, VersionID: personal.VersionID, Mode: skills.Always},
		{SkillID: s.ID, VersionID: other.VersionID, Mode: skills.Always},
		{SkillID: s.ID, VersionID: s.VersionID, Mode: skills.OnDemand},
		{SkillID: s.ID, Mode: skills.Always},
	} {
		if _, err := svc.SaveAppWorkflow(f.app, "51", skillGraph(t, forbidden)); err == nil {
			t.Fatalf("saved forbidden binding %+v", forbidden)
		}
	}
	if _, err := svc.SaveAppWorkflow(f.app, "53", skillGraph(t, b)); err == nil {
		t.Fatal("foreign actor saved skill through forged graph user_id")
	}
	release, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	params := plaza.ReleasedWorkflowRunParams{UserID: "52", Query: "original"}
	state, err := plaza.PrepareReleasedWorkflowForStream(release, "run", params)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := skills.MemberLibrary(f.db, "42", "51").SetEnabled(s.ID, s.Revision, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PublishAppWorkflow(f.app, "51"); err == nil {
		t.Fatal("published a disabled skill")
	}
	if _, err := plaza.PrepareReleasedWorkflowForStream(release, "later", params); err == nil {
		t.Fatal("started a new run with a disabled skill")
	}
	var n int64
	if err := f.db.Model(&plaza_chat_conversation.PlazaChatConversation{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatal("failed preparation must not create a conversation")
	}
	result := workflow.RunGraph(f.ctx, *state.Graph, state.RunOption, make(chan any, 32))
	if result.Err == nil || result.ByNode["aabbccdd"].ErrorField != "skill_bindings" || len(f.stub.calls) != 0 {
		t.Fatal("disabled skill reached inference or error field missing")
	}
}
