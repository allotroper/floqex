package attachments_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	controller "github.com/allotroper/floqex/api/app/http/controllers/api/v1/attachments"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	model "github.com/allotroper/floqex/api/app/models/attachment"
	a "github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/mcpclient"
	"github.com/gin-gonic/gin"
	"github.com/minio/minio-go/v7"
)

func TestImportAndNetworkPolicy(t *testing.T) {
	f := setup(t)
	var requests, attempts atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := requests.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Host != "example.com" {
			t.Error("unexpected upstream credentials or host")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "https://example.com/image", http.StatusFound)
			return
		case "/large":
			w.Header().Set("Content-Type", "image/png")
			w.(http.Flusher).Flush()
			io.Copy(w, bytes.NewReader(make([]byte, a.MaxBytes+1)))
			return
		case "/image":
			if i == 1 {
				close(started)
				<-release
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(synthetic(2))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	public := netip.MustParseAddr("8.8.8.8")
	network := mcpclient.Network{RootCAs: roots, LookupNetIP: func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != "example.com." {
			t.Errorf("wrong DNS lookup: %s", host)
		}
		return []netip.Addr{public}, nil
	}, DialContext: func(ctx context.Context, proto, target string) (net.Conn, error) {
		attempts.Add(1)
		if target != "8.8.8.8:443" {
			t.Error("dial target was not pinned")
		}
		return (&net.Dialer{}).DialContext(ctx, proto, server.Listener.Addr().String())
	}}
	setupNetwork := func(n mcpclient.Network) context.Context {
		return a.WithResources(t.Context(), a.Resources{Objects: f.mem, Network: n})
	}
	ctx := setupNetwork(network)
	remote := a.Input{Type: "image", URL: "https://example.com/image?signature=private-url-canary"}
	in := a.Inputs{f.upload(t, f.api, 1), remote}
	prepare := func() (a.Inputs, error) { return a.Prepare(ctx, f.db, f.api, "repeat", "ordered-digest", in) }
	var out a.Inputs
	var firstErr error
	finished := make(chan struct{})
	go func() { defer close(finished); out, firstErr = prepare() }()
	select {
	case <-started:
	case <-finished:
		t.Fatal("import did not reach server", firstErr)
	}
	_, dupErr := prepare()
	close(release)
	<-finished
	if !errors.Is(dupErr, a.ErrConflict) {
		t.Fatal("duplicate not fenced", dupErr)
	}
	must(t, firstErr)
	if len(out) != 2 || out[0].FileID != in[0].FileID || out[1].FileID == "" || out[1].URL != "" {
		t.Fatal("invalid resolved request")
	}
	encoded, _ := json.Marshal(out)
	var reservation model.Import
	must(t, f.db.Take(&reservation).Error)
	if bytes.Contains(encoded, []byte("private-url-canary")) || strings.Contains(reservation.Resolved, "private-url-canary") {
		t.Fatal("URL leaked")
	}
	retried, err := prepare()
	must(t, err)
	if requests.Load() != 1 || retried[1].FileID != out[1].FileID {
		t.Fatal("reimport on retry")
	}
	if _, err := a.Prepare(ctx, f.db, f.api, "repeat", "another-digest", in); !errors.Is(err, a.ErrConflict) {
		t.Fatal("accepted conflicting import")
	}
	run := a.Run{Scope: f.api, Kind: "workflow", ID: "4fdcaf7e-862a-4e1b-85f4-5a8c0448cdcd", ConversationID: "111"}
	must(t, a.Bind(f.db, run, out))
	images, err := a.Images(f.ctx, f.db, run, "", true)
	must(t, err)
	if len(images) != 2 || !bytes.Equal(images[1].Data, synthetic(2)) {
		t.Fatal("mixed input order changed")
	}
	for _, ip := range []string{"127.0.0.1", "169.254.169.254", "10.0.0.1", "::1", "::ffff:10.0.0.1", "2001:db8::1", "fe80::1", "198.51.100.3"} {
		disallowed := network
		disallowed.LookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{public, netip.MustParseAddr(ip)}, nil
		}
		_, err := a.Prepare(setupNetwork(disallowed), f.db, f.api, "", "", a.Inputs{remote})
		if !errors.Is(err, a.ErrInvalid) || !strings.Contains(err.Error(), "attachments[0]") || strings.Contains(err.Error(), "canary") {
			t.Fatal("unsafe lookup", ip, err)
		}
	}
	if attempts.Load() != 1 {
		t.Fatal("attempted a disallowed connection")
	}
	for _, tc := range []struct {
		path string
		code int
	}{{"/redirect", 422}, {"/large", 413}, {"/gone", 422}} {
		_, err := a.Prepare(ctx, f.db, f.api, "release-on-error", "tmp", a.Inputs{{Type: "image", URL: "https://example.com" + tc.path + "?signature=private-url-canary"}})
		if a.Status(err) != tc.code || strings.Contains(err.Error(), "private-url-canary") {
			t.Errorf("bad remote error: %v", err)
		}
	}
	if requests.Load() != 4 {
		t.Fatal("redirect followed or retry not released")
	}
	must(t, f.db.Exec("UPDATE api_keys SET enabled=false").Error)
	if _, err := a.Images(f.ctx, f.db, run, "", true); !errors.Is(err, a.ErrDenied) {
		t.Fatal("revoked credential read image")
	}
}

func TestAttachmentRoutes(t *testing.T) {
	f := setup(t)
	previous := database.DB
	database.DB = f.db
	t.Cleanup(func() { database.DB = previous })
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("current_user_id", c.GetHeader("X-Test-User")) })
	const web = "/v1/workspace/:workspace_id/apps/:app_id/attachments"
	const endpoint = "/v1/workspace/10/apps/30/attachments"
	const externalEndpoint = "/v1/external/agents/31/files"
	router.POST(web, controller.Upload)
	router.GET(web+"/:file_id/content", controller.Preview)
	external.RegisterAgents(router.Group("/v1"))
	call := func(path, user, token, origin string, body []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		var req *http.Request
		if body == nil {
			req = httptest.NewRequestWithContext(f.ctx, "GET", path, nil)
		} else {
			var b bytes.Buffer
			wr := multipart.NewWriter(&b)
			part, err := wr.CreateFormFile("file", "private-filename.png")
			must(t, err)
			_, err = part.Write(body)
			must(t, err)
			if origin != "" {
				must(t, wr.WriteField("origin", origin))
			}
			must(t, wr.Close())
			req = httptest.NewRequestWithContext(f.ctx, "POST", path, &b)
			req.Header.Set("Content-Type", wr.FormDataContentType())
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		if bytes.Contains(w.Body.Bytes(), []byte("private-filename")) || bytes.Contains(w.Body.Bytes(), []byte("chat-inputs/")) {
			t.Fatal("private storage details leaked")
		}
		return w
	}
	body := synthetic(1)
	call(endpoint, "20", "", "", body, 422)
	call(endpoint, "20", "", "api", body, 422)
	call(endpoint, "21", "", "debug", body, 404)
	call(endpoint, "20", "", "debug", []byte("malformed"), 422)
	call(endpoint, "20", "", "debug", make([]byte, a.MaxBytes+1), 413)
	f.mem.putErr = minio.ErrorResponse{Code: "XMinioStorageFull", Message: "private storage detail"}
	for _, rec := range []*httptest.ResponseRecorder{
		call(endpoint, "21", "", "plaza", body, http.StatusInsufficientStorage),
		call(externalEndpoint, "", f.token, "", body, http.StatusInsufficientStorage),
	} {
		if !strings.Contains(rec.Body.String(), "存储空间不足") || strings.Contains(rec.Body.String(), "private storage detail") {
			t.Fatal("missing or unsafe storage capacity error")
		}
	}
	f.mem.putErr = errors.New("private storage detail")
	if rec := call(endpoint, "21", "", "plaza", body, http.StatusServiceUnavailable); strings.Contains(rec.Body.String(), "private storage detail") {
		t.Fatal("storage failure exposed internal details")
	}
	f.mem.putErr = nil
	upload := call(endpoint, "21", "", "plaza", body, 200)
	var data struct{ Data a.View }
	must(t, json.Unmarshal(upload.Body.Bytes(), &data))
	preview := endpoint + "/" + data.Data.FileID + "/content"
	got := call(preview, "21", "", "", nil, 200)
	if got.Header().Get("Cache-Control") != "private, no-store" || got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), body) {
		t.Fatal("unsafe preview")
	}
	call(preview, "20", "", "", nil, 404)
	call(externalEndpoint, "", "", "", body, 401)
	call(externalEndpoint, "", f.token, "debug", body, 422)
	remote := call(externalEndpoint, "", f.token, "", body, 200)
	must(t, json.Unmarshal(remote.Body.Bytes(), &data))
	call("/v1/workspace/10/apps/31/attachments/"+data.Data.FileID+"/content", "20", "", "", nil, 404)
	must(t, f.db.Exec("UPDATE core_app_releases SET enabled=false").Error)
	call(preview, "21", "", "", nil, 404)
	call(externalEndpoint, "", f.token, "", body, 403)
}
