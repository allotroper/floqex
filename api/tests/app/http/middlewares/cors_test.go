package middlewares_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/gin-gonic/gin"
)

func TestExternalAPIPreflight(t *testing.T) {
	const allowed = "https://app.example.com"
	t.Setenv("cors.allow_origins", allowed)
	t.Setenv("cors.allow_methods", "*")
	t.Setenv("cors.allow_headers", "*")
	r := gin.New()
	r.Use(middlewares.Cors())
	preflight := func(path, origin string, wantStatus int) http.Header {
		t.Helper()
		req := httptest.NewRequest(http.MethodOptions, path, nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("preflight for %s got HTTP %d", path, rec.Code)
		}
		return rec.Header()
	}
	for _, path := range []string{"/v1/external/agents", "/v1/external/agents/30/runs", "/v1/external/agents/30/runs/9"} {
		headers := preflight(path, allowed, http.StatusNoContent)
		if headers.Get("Access-Control-Allow-Origin") != allowed || headers.Get("Access-Control-Allow-Credentials") != "" ||
			!strings.Contains(headers.Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Fatalf("missing explicit Bearer support or wrong origin/credentials for %s", path)
		}
		if denied := preflight(path, "https://other.example.com", http.StatusForbidden); denied.Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("unexpected CORS allow origin")
		}
	}
	for _, path := range []string{"/admin/v1/settings", "/v1/workspace/1/api-keys"} {
		if preflight(path, allowed, http.StatusNoContent).Get("Access-Control-Allow-Headers") != "*" {
			t.Fatal("external API preflight changed unrelated routes")
		}
	}
}
