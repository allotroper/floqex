package harness_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/allotroper/floqex/api/app/models/harness"
	"github.com/allotroper/floqex/api/app/services/harness"
	"github.com/allotroper/floqex/api/app/services/mcp"
	llm "github.com/allotroper/floqex/api/library/deepcore/harnessmodel"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/allotroper/floqex/api/tests/internal/mcpstub"
	"gorm.io/gorm"
)

// Run the real MCP transport across two connections with identically named
// tools. The publisher and the plaza user must have distinct personal tokens.
func TestHarnessMCPTLS(t *testing.T) {
	db := database(t)
	c := setupTeam(t, db)
	if err := db.Exec("UPDATE workspace_has_users SET role=CASE WHEN user_id=20 THEN 'owner' ELSE 'member' END").Error; err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	t.Setenv("APPENV_MCP_CREDENTIAL_KEY", base64.StdEncoding.EncodeToString(key))
	personal, publisher, service := rand.Text(), rand.Text(), rand.Text()
	var calls atomic.Int32
	network := mcpstub.Network(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     int
			Method string
			Params struct{ Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		var result string
		switch q.Method {
		case "server/discover":
			result = `{"supportedVersions":["2026-07-28"],"capabilities":{"tools":{}}}`
		case "tools/list":
			result = `{"tools":[{"name":"lookup","description":"find","inputSchema":{"type":"object"}}]}`
		case "tools/call":
			want := map[string]string{"/service": service, "/personal": personal}[r.URL.Path]
			if want == "" || r.Header.Get("Authorization") != "Bearer "+want || q.Params.Name != "lookup" {
				t.Error("identity or route mismatch")
			}
			calls.Add(1)
			result = fmt.Sprintf(`{"content":[{"type":"text","text":%q}]}`, r.URL.Path)
		default:
			t.Error("unexpected method")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, q.ID, result)
	})
	ctx := mcp.WithClient(t.Context(), mcpclient.NewWithNetwork(network))
	for _, mode := range []string{"service", "personal"} {
		input := mcp.ConnectionInput{Name: mode, Endpoint: "https://example.com/" + mode, AuthMode: mode, Enabled: new(true)}
		if mode == "service" {
			input.Token = &service
		}
		con, err := mcp.Save(ctx, db, "10", "20", "", input)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "personal" {
			for id, token := range map[string]string{"20": publisher, "21": personal} {
				if _, err := mcp.SaveCredential(ctx, db, "10", id, con.ID, con.Revision, token); err != nil {
					t.Fatal(err)
				}
			}
		}
		p, err := mcp.PreviewSync(ctx, db, "10", "20", con.ID, con.Revision)
		if err != nil {
			t.Fatal(err)
		}
		con, err = mcp.Sync(ctx, db, "10", "20", con.ID, con.Revision, p.PreviewID)
		if err != nil || len(con.Tools) != 1 {
			t.Fatal("missing catalog", err)
		}
		con, err = mcp.Review(ctx, db, "10", "20", con.ID, con.Tools[0].ID, mcp.ReviewInput{Revision: con.Revision, Policy: "auto", Effect: "read", Enabled: new(true)})
		if err != nil {
			t.Fatal(err)
		}
		c.RootRole.MCPBindings = append(c.RootRole.MCPBindings, mcp.Binding{ConnectionID: con.ID, ToolID: con.Tools[0].ID, FollowLatest: true})
	}
	c = save(t, db, owner, c)
	publish(t, db, owner, c)
	s, err := harness.NewAgentService(db, func(_ context.Context, _ *gorm.DB, req llm.Request) (llm.Turn, error) {
		raw, _ := json.Marshal(req)
		for _, secret := range []string{personal, publisher, service, "example.com"} {
			if strings.Contains(string(raw), secret) {
				t.Error("sensitive data exposed to model")
			}
		}
		if len(req.History) == 0 {
			if len(req.Tools) != 2 || req.Tools[0].Name == req.Tools[1].Name || !strings.Contains(req.Tools[0].Description, "service") || !strings.Contains(req.Tools[1].Description, "personal") {
				t.Fatal("aliases not distinguishable")
			}
			return llm.Turn{Calls: []llm.Call{call("a", req.Tools[0].Name, "{}"), call("b", req.Tools[1].Name, "{}")}}, nil
		}
		if strings.Join(req.History[0].Results, ",") != "/service,/personal" {
			t.Error("tool result routed to wrong slot")
		}
		return llm.Turn{Text: "ok"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.SubmitAgent(ctx, member, model.OriginPlaza, harness.Submission{RequestID: "tls", Query: "lookup"})
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if worked, err := worker(s, "w").Once(ctx); err != nil || !worked {
			t.Fatal("worker", err)
		}
	}
	v = snapshot(t, s, member, v.RunID)
	if calls.Load() != 2 || v.Status != harness.Succeeded || v.Steps[1].ConnectionName != "service" || v.Steps[2].AuthMode != "personal" {
		t.Fatal("identity metadata or dispatch failed", v.Status)
	}
	// The issuer has a real personal credential for this connection. A key
	// granted the same published application must never inherit that secret.
	scope := newAPIKey(t, db)
	if _, err := s.SubmitAPI(ctx, scope, "api", "lookup"); !errors.Is(err, harness.ErrAPIPersonalMCP) {
		t.Fatal("API accepted a personal MCP credential", err)
	}
	count(t, db, &model.Run{}, 1)
}
