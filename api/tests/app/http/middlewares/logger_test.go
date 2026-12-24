package middlewares_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/allotroper/floqex/api/library/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestModelAccessLogs(t *testing.T) {
	core, logs := observer.New(zap.DebugLevel)
	prev := logger.Logger
	logger.Logger = zap.New(core)
	t.Cleanup(func() { logger.Logger = prev })
	router := gin.New()
	router.Use(middlewares.Logger())
	for _, route := range []string{
		"/v1/workspace/1/api-keys",
		"/v1/workspace/1/api-keys/3",
		"/v1/workspace/1/api-keys/3/reveal",
		"/v1/external/agents/2/runs",
		"/v1/external/agents/2/runs/3",
		"/v1/workspace/1/skills/import",
		"/v1/workspace/1/skills/3/script-grants",
		"/v1/workspace/1/apps/2/skill-grants",
		"/v1/workspace/1/mcp/connections",
		"/v1/workspace/1/mcp/connections/2/credential",
		"/v1/workspace/1/approvals/9/decisions",
		"/v1/workspace/1/providers",
		"/v1/workspace/1/providers/2",
		"/v1/workspace/1/providers/2/models/3/test",
		"/v1/workspace/1/apps/2/workflows/draws/run",
		"/v1/workspace/1/apps/2/attachments",
		"/v1/workspace/1/apps/2/attachments/check-upload",
		"/v1/workspace/1/apps/2/attachments/private-marker/content",
		"/v1/workspace/1/apps/2/harness/draft",
		"/v1/workspace/1/apps/2/harness/debug-runs",
		"/v1/workspace/1/apps/2/runs/3/events",
		"/v1/workspace/1/apps/2/runs/3/commands",
		"/v1/plaza/workspace/1/apps/2/runs",
		"/v1/plaza/workspace/1/apps/2/run",
	} {
		router.Any(route, func(c *gin.Context) {
			body, err := io.ReadAll(c.Request.Body)
			if err != nil || len(body) == 0 {
				t.Error("middleware consumed request body")
			}
			_ = c.Error(errors.New("secret-marker"))
			c.String(http.StatusUnprocessableEntity, "response-marker")
		})
		r := httptest.NewRequest(http.MethodPost, route, strings.NewReader(`{"secret_key":"request-marker"}`))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		entries := logs.TakeAll()
		if w.Code != 422 || w.Body.String() != "response-marker" || len(entries) != 1 {
			t.Fatalf("unexpected response or log count for %s", route)
		}
		fields := entries[0].ContextMap()
		if fields["errors"] != nil || fields["Request Body"] != nil || fields["Response Body"] != nil || fields["request"] != "POST "+strings.Replace(route, "private-marker", ":file_id", 1) {
			t.Errorf("log should keep metadata only for %s", route)
		}
	}
}
