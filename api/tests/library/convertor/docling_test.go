package convertor_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/library/convertor"
)

func TestDoclingContract(t *testing.T) {
	for _, ext := range []string{"pdf", "png", "jpg", "jpeg", "tif", "tiff", "bmp", "webp", "xlsx", "pptx"} {
		t.Run(ext, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/convert/file" {
					t.Error("wrong Docling endpoint")
				}
				f, header, err := r.FormFile("files")
				if err != nil {
					t.Error(err)
					return
				}
				defer f.Close()
				body, err := io.ReadAll(f)
				if err != nil || string(body) != "sample" || header.Filename != "document."+ext {
					t.Error("unexpected payload")
				}
				format := "image"
				if ext == "pdf" || ext == "xlsx" || ext == "pptx" {
					format = ext
				}
				for k, v := range map[string]string{"from_formats": format, "to_formats": "md", "image_export_mode": "placeholder", "do_ocr": "true", "ocr_preset": "rapidocr", "do_table_structure": "true"} {
					if r.FormValue(k) != v {
						t.Errorf("unexpected %s: %q", k, r.FormValue(k))
					}
				}
				io.WriteString(w, `{"status":"success","document":{"md_content":"<!-- image -->\n\n示例 0123"}}`)
			}))
			defer server.Close()
			t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL+"/")
			b, err := convertor.ConvertForIndex(t.Context(), ext, []byte("sample"))
			if err != nil || string(b) != "示例 0123" {
				t.Fatalf("result %q, %v", b, err)
			}
		})
	}

	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"no-text", 200, `{"status":"success","document":{"md_content":" <!-- image --> "}}`},
		{"missing", 200, `{"status":"success"}`},
		{"partial", 200, `{"status":"partial_success","document":{"md_content":"secret"}}`},
		{"error-list", 200, `{"status":"success","errors":[{"message":"secret"}],"document":{"md_content":"partial"}}`},
		{"malformed", 200, `{"status":"success"}extra`},
		{"failed", 422, "secret"}, {"timeout", 504, "secret"}, {"unavailable", 503, "secret"},
		{"redirect", 307, "secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/unexpected" {
					t.Error("document was redirected")
				}
				if tc.code == 307 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			t.Setenv("APPENV_DEEPCORE.DOCLING_URL", server.URL)
			if b, err := convertor.ConvertForIndex(t.Context(), "pdf", []byte("sample")); err == nil || len(b) > 0 || strings.Contains(err.Error(), "secret") {
				t.Fatalf("expected sanitized failure, got %q %v", b, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	t.Setenv("APPENV_DEEPCORE.DOCLING_URL", "http://127.0.0.1:1")
	if _, err := convertor.ConvertForIndex(ctx, "pdf", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel not propagated: %v", err)
	}
}
