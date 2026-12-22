package workflow_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/exceptions"
	"github.com/allotroper/floqex/api/app/models"
	"github.com/allotroper/floqex/api/app/models/core_app"
	"github.com/allotroper/floqex/api/app/models/core_app_memory_config"
	"github.com/allotroper/floqex/api/app/models/core_app_release"
	"github.com/allotroper/floqex/api/app/models/core_app_workflow"
	"github.com/allotroper/floqex/api/app/models/core_memory_library"
	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	datasetpb "github.com/allotroper/floqex/api/app/rpc/pb/client/dataset"
	"github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/app"
	"github.com/allotroper/floqex/api/app/services/skills"
	svc "github.com/allotroper/floqex/api/app/services/workflow"
	rt "github.com/allotroper/floqex/api/app/services/workflowruntime"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/snowflake"
)

func TestWorkflowSnapshotSkills(t *testing.T) {
	f := setupSkillWorkflow(t)
	s := f.publish(t, "42", "51", skills.Workspace, "first", skills.Skill{})
	raw := skillGraph(t, skills.Binding{SkillID: s.ID, FollowLatest: true, Mode: skills.Always})
	g := strings.TrimSuffix(string(raw), "]}") + `,{"slug":"start","id":"11111111"},{"slug":"output_message","id":"bbbbbbbb","inputs":{"data":[{"name":"output","value":"{{aabbccdd.answer}}"}]}}]}`
	if _, err := svc.SaveAppWorkflow(f.app, "51", json.RawMessage(g)); err != nil {
		t.Fatal(err)
	}
	r, err := svc.PublishAppWorkflow(f.app, "51")
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	if err := rt.PinSkills(f.db, "42", "50", *r.VersionID, "52", versions); err != nil || versions[s.ID] != s.VersionID {
		t.Fatalf("missing pin %v", err)
	}
	next := f.publish(t, "42", "51", skills.Workspace, "second", s)
	req := rt.Request{AppID: "50", VersionID: *r.VersionID, WorkspaceID: "42", UserID: "101", MemberID: "52", RunID: "81", ConversationID: "71", SkillVersions: versions, MemoryScope: "api:101:62"}
	if _, err := rt.Execute(f.ctx, f.db, req); err != nil {
		t.Fatal(err)
	}
	if len(f.stub.calls) != 1 || !strings.HasSuffix((<-f.stub.calls).SystemPrompt, "first") {
		t.Fatal("followed skill changed during task")
	}
	req.MemberID = "53"
	if _, err := rt.Execute(f.ctx, f.db, req); !errors.Is(err, rt.ErrConfiguration) {
		t.Fatalf("foreign member: %v", err)
	}
	req.MemberID = "52"
	if _, err := skills.MemberLibrary(f.db, "42", "51").SetEnabled(next.ID, next.Revision, false); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Execute(f.ctx, f.db, req); !errors.Is(err, rt.ErrConfiguration) || len(f.stub.calls) != 0 {
		t.Fatalf("disabled skill: %v", err)
	}
}

func TestWorkflowSnapshotMemory(t *testing.T) {
	collections := map[string]string{}
	var marker string
	setupTemplateRPC(t, func(req, resp any) error {
		var ds store.Dataset
		switch r := req.(type) {
		case *inference.ChatGenerateWorkerRequest:
			out := resp.(*inference.ChatGenerateWorkerResponse)
			out.Done, out.Answer = true, marker
			if strings.Contains(r.UserPrompt, `"keep"`) {
				out.Answer = `{"keep":true}`
			}
		case *datasetpb.SearchSegmentsRequest:
			if err := json.Unmarshal([]byte(r.Dataset), &ds); err != nil {
				return err
			}
			resp.(*datasetpb.SearchSegmentsResponse).Results = fmt.Sprintf(`[{"page_content":%q}]`, collections[ds.Collection.Name])
		case *datasetpb.WriteSegmentRequest:
			if err := json.Unmarshal([]byte(r.Dataset), &ds); err != nil {
				return err
			}
			collections[ds.Collection.Name] = r.Content
			reply := resp.(*datasetpb.WriteSegmentResponse)
			reply.IndexNodeId, reply.IndexNodeHash = snowflake.GetStringID(), "test"
		default:
			return fmt.Errorf("unexpected RPC %T", req)
		}
		return nil
	})
	old := snowflake.Node
	snowflake.InitSnowflakeNode()
	t.Cleanup(func() { snowflake.Node = old })
	db := database.DB
	if err := db.AutoMigrate(&core_app.CoreApp{}, &core_app_workflow.CoreAppWorkflow{}, &core_app_release.CoreAppRelease{}, &core_app_release.Version{}, &core_app_memory_config.CoreAppMemoryConfig{}, &core_memory_library.CoreMemoryLibrary{}, &core_memory_segment.CoreMemorySegment{}); err != nil {
		t.Fatal(err)
	}
	a := core_app.CoreApp{BaseModel: models.BaseModel{ID: "50"}, WorkspaceId: "42", Mode: core_app.AppModeWorkflow}
	for _, row := range []any{&a,
		&core_provider_model.CoreProviderModel{BaseModel: models.BaseModel{ID: "3"}, ProviderId: "1", ModelType: "text-embedding", ModelName: "test-embedding", IsAvailable: true},
		&core_app_memory_config.CoreAppMemoryConfig{WorkspaceId: "42", AppId: "50", EmbeddingProviderId: "1", EmbeddingProviderModelId: "3"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const raw = `{"nodes":[
		{"id":"11111111","slug":"start"},
		{"id":"22222222","slug":"memory_read","user_id":"999","inputs":{"data":[{"name":"source_id","value":"99"},{"name":"content","value":"query"}]},"retrieval_method":{"search_method":"semantic_search"}},
		{"id":"33333333","slug":"memory_write","user_id":"999","inputs":{"data":[{"name":"source_id","value":"99"},{"name":"content","value":"{{11111111.text}}"}]},"summary_model":{"provider_id":"1","model_id":"2"},"enable_short_term":true,"enable_long_term":true},
		{"id":"44444444","slug":"output_message","inputs":{"data":[{"name":"output","value":"ok"}]},"return_fields":[{"name":"previous","type":"array","source":"node","node_id":"22222222","field":"memory_results"}]}
	],"edges":[{"from_node_id":"22222222","to_node_id":"33333333"}]}`
	if _, err := svc.SaveAppWorkflow(a, "51", json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	pub, err := svc.PublishAppWorkflow(a, "51")
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range []struct{ user, conversation, scope, value, want string }{
		{"51", "71", "plaza:61", "first", ""},
		{"52", "71", "plaza:61", "other member", ""},
		{"51", "72", "plaza:61", "new conversation", ""},
		{"51", "71", "debug:61", "debug", ""},
		{"51", "71", "plaza:62", "other app", ""},
		{"81", "71", "api:61", "key one", ""},
		{"82", "71", "api:61", "key two", ""},
		{"81", "71", "api:61", "key one again", "key one"},
		{"51", "71", "plaza:61", "final", "first"},
	} {
		marker = turn.value
		got, err := rt.Execute(t.Context(), db, rt.Request{WorkspaceID: "42", AppID: "50", VersionID: *pub.VersionID, UserID: turn.user, MemberID: "51", RunID: snowflake.GetStringID(), ConversationID: turn.conversation, MemoryScope: turn.scope, Text: marker})
		if err != nil || fmt.Sprint(got.Fields["previous"]) != "["+turn.want+"]" {
			t.Fatalf("memory isolation %q: %+v %v", marker, got, err)
		}
	}
	var libs []core_memory_library.CoreMemoryLibrary
	if err := db.Find(&libs).Error; err != nil || len(libs) != 13 {
		t.Fatalf("expected 7 private short and 6 long term libraries, got %d: %v", len(libs), err)
	}
	for _, lib := range libs {
		if lib.SourceId == "99" || lib.SourceId == "999" || len(lib.Scope) > 32 {
			t.Fatal("invalid source or scope")
		}
		if _, err := app.GetAppMemoryLibrary("42", "50", lib.ID, "51"); !errors.Is(err, exceptions.ErrMemoryLibraryNotFound) {
			t.Fatalf("shared management exposed a Harness memory: %v", err)
		}
	}
}
