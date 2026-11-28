package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testSPA() *SPA {
	fsys := fstest.MapFS{
		"index.html":        {Data: []byte("<html>app</html>")},
		"favicon.svg":       {Data: []byte("<svg/>")},
		"assets/app-123.js": {Data: []byte("console.log(1)")},
	}
	return NewSPA(fsys, http.HandlerFunc(http.NotFound))
}

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestSPA(t *testing.T) {
	s := testSPA()
	tests := []struct {
		name, method, path string
		status             int
		bodyHas, cache     string
	}{
		{"root serves index", "GET", "/", 200, "app", "no-cache"},
		{"client route falls back", "GET", "/pos/123/edit", 200, "app", "no-cache"},
		{"hashed asset cached", "GET", "/assets/app-123.js", 200, "console", "immutable"},
		{"other static file", "GET", "/favicon.svg", 200, "svg", "no-cache"},
		{"missing file with ext is 404", "GET", "/missing.png", 404, "", ""},
		{"traversal stays in fs", "GET", "/../../etc/passwd", 200, "app", "no-cache"},
		{"directory falls back", "GET", "/assets", 200, "app", "no-cache"},
		{"index.html direct", "GET", "/index.html", 200, "app", "no-cache"},
		{"post rejected", "POST", "/pos", 405, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(s, tc.method, tc.path)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if !strings.Contains(rec.Body.String(), tc.bodyHas) {
				t.Errorf("body %q missing %q", rec.Body.String(), tc.bodyHas)
			}
			if tc.cache != "" && !strings.Contains(rec.Header().Get("Cache-Control"), tc.cache) {
				t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tc.cache)
			}
		})
	}
}

func TestSPANotBuilt(t *testing.T) {
	s := NewSPA(fstest.MapFS{}, http.HandlerFunc(http.NotFound))
	if s.Built() {
		t.Fatal("Built() = true for empty fs")
	}
	if rec := get(s, "GET", "/"); rec.Code != 404 {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
