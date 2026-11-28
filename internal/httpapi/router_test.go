package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/middleware"
)

type fakeDB struct {
	err   error
	delay time.Duration
}

func (f fakeDB) Check(ctx context.Context) error {
	select {
	case <-time.After(f.delay):
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type errBody struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	} `json:"error"`
}

func newTestRouter(db fakeDB, logs io.Writer) http.Handler {
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return NewRouter(Deps{
		Logger: logger,
		DB:     db,
		Static: fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}},
	})
}

func do(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealthOK(t *testing.T) {
	rec := do(newTestRouter(fakeDB{}, io.Discard), "GET", "/health")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	if rec.Header().Get(middleware.RequestIDHeader) == "" {
		t.Error("missing X-Request-ID")
	}
}

func TestHealthDBDownHidesError(t *testing.T) {
	var logs bytes.Buffer
	secret := `pq: password authentication failed for user "postgres" at db.internal:5432`
	rec := do(newTestRouter(fakeDB{err: errors.New(secret)}, &logs), "GET", "/health")
	if rec.Code != 503 {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "db.internal") {
		t.Errorf("driver error leaked to client: %s", rec.Body.String())
	}
	var b errBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Error.Code != "unavailable" || b.Error.RequestID == "" {
		t.Errorf("unexpected body %s (err %v)", rec.Body.String(), err)
	}
	if !strings.Contains(logs.String(), "password authentication failed") {
		t.Error("full error should be logged server-side")
	}
}

func TestHealthTimeout(t *testing.T) {
	// Real handler uses 2s; a DB that hangs longer must yield 503, not hang.
	start := time.Now()
	rec := do(newTestRouter(fakeDB{delay: 10 * time.Second}, io.Discard), "GET", "/health")
	if rec.Code != 503 {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("health check took %v, want ~2s", d)
	}
}

func TestUnknownAPIRouteIsJSON404(t *testing.T) {
	rec := do(newTestRouter(fakeDB{}, io.Discard), "GET", "/api/nope")
	if rec.Code != 404 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("status = %d, content-type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestSPAFallback(t *testing.T) {
	rec := do(newTestRouter(fakeDB{}, io.Discard), "GET", "/pos/42")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "app") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestRequestIDPropagation(t *testing.T) {
	h := newTestRouter(fakeDB{}, io.Discard)
	req := httptest.NewRequest("GET", "/health", nil)
	req.Header.Set(middleware.RequestIDHeader, "upstream-id-1234")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get(middleware.RequestIDHeader); got != "upstream-id-1234" {
		t.Errorf("request id = %q", got)
	}

	req = httptest.NewRequest("GET", "/health", nil)
	req.Header.Set(middleware.RequestIDHeader, "bad id\r\ninjected")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get(middleware.RequestIDHeader); got == "" || strings.Contains(got, "injected") {
		t.Errorf("invalid upstream id was accepted: %q", got)
	}
}

// Exercises the same middleware chain as NewRouter with handlers that panic
// or return raw errors.
func TestPanicAndRawErrorsAreHidden(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	r := chi.NewRouter()
	r.Use(middleware.RequestID(logger), middleware.AccessLog, middleware.Recover)
	r.Get("/panic", func(http.ResponseWriter, *http.Request) {
		panic("secret panic detail")
	})
	r.Method("GET", "/sqlerr", httpx.HandlerFunc(func(http.ResponseWriter, *http.Request) error {
		return errors.New(`ERROR: relation "users" does not exist (SQLSTATE 42P01)`)
	}))

	for _, path := range []string{"/panic", "/sqlerr"} {
		rec := do(r, "GET", path)
		if rec.Code != 500 {
			t.Fatalf("%s: status = %d", path, rec.Code)
		}
		body := rec.Body.String()
		for _, leak := range []string{"secret panic", "SQLSTATE", "relation", "goroutine", ".go:"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s: response leaks %q: %s", path, leak, body)
			}
		}
		var b errBody
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Error.Code != "internal" {
			t.Errorf("%s: body = %s", path, body)
		}
	}
	if !strings.Contains(logs.String(), "secret panic detail") || !strings.Contains(logs.String(), "stack") {
		t.Error("panic and stack should be logged")
	}
	if !strings.Contains(logs.String(), `"status":500`) {
		t.Error("access log should record the 500")
	}
}
