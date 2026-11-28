package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/auth"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/middleware"
)

const (
	leadID     = "11111111-1111-1111-1111-111111111111"
	creatorID  = "22222222-2222-2222-2222-222222222222"
	testSecret = "0123456789abcdef0123456789abcdef"
)

type memUsers map[string]domain.User

func (m memUsers) UserByUsername(_ context.Context, n string) (domain.User, error) {
	if u, ok := m[n]; ok {
		return u, nil
	}
	return domain.User{}, domain.ErrNotFound
}

func (m memUsers) UserByID(_ context.Context, id string) (domain.User, error) {
	for _, u := range m {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

var sharedHash = func() string { h, _ := auth.Bcrypt{}.Hash("correct-horse"); return h }()

func newAuthEnv() (*auth.Service, memUsers) {
	users := memUsers{
		"lead1":    {ID: leadID, Username: "lead1", DisplayName: "Team Lead", PasswordHash: sharedHash, IsActive: true, Roles: []domain.Role{domain.RoleCreator, domain.RoleApprover}},
		"creator1": {ID: creatorID, Username: "creator1", DisplayName: "Creator One", PasswordHash: sharedHash, IsActive: true, Roles: []domain.Role{domain.RoleCreator}},
	}
	svc := &auth.Service{Users: users, Tokens: auth.NewTokens(testSecret), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return svc, users
}

func newAuthRouter(svc *auth.Service) http.Handler {
	return NewRouter(Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		DB:     fakeDB{},
		Auth:   svc,
		Static: fstest.MapFS{"index.html": {Data: []byte("app")}},
	})
}

func req(method, path, body string, mods ...func(*http.Request)) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("X-Requested-With", "fetch")
	for _, m := range mods {
		m(r)
	}
	return r
}

func withCookie(c *http.Cookie) func(*http.Request) {
	return func(r *http.Request) { r.AddCookie(c) }
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatal("no session cookie set")
	return nil
}

func TestLoginErrorIdenticalForUnknownUserAndWrongPassword(t *testing.T) {
	svc, _ := newAuthEnv()
	h := newAuthRouter(svc)
	unknown := serve(h, req("POST", "/api/auth/login", `{"username":"nobody","password":"correct-horse"}`))
	wrong := serve(h, req("POST", "/api/auth/login", `{"username":"lead1","password":"wrong-horse"}`))

	if unknown.Code != 401 || wrong.Code != 401 {
		t.Fatalf("status unknown=%d wrong=%d", unknown.Code, wrong.Code)
	}
	strip := func(b string) string { // request_id differs per request by design
		var m map[string]map[string]any
		_ = json.Unmarshal([]byte(b), &m)
		delete(m["error"], "request_id")
		out, _ := json.Marshal(m)
		return string(out)
	}
	if strip(unknown.Body.String()) != strip(wrong.Body.String()) {
		t.Errorf("bodies differ:\n%s\n%s", unknown.Body, wrong.Body)
	}
	if len(unknown.Result().Cookies()) != 0 || len(wrong.Result().Cookies()) != 0 {
		t.Error("failed login must not set a cookie")
	}
}

func TestLoginSetsSecureCookieAndMeWorks(t *testing.T) {
	svc, _ := newAuthEnv()
	h := newAuthRouter(svc)
	rec := serve(h, req("POST", "/api/auth/login", `{"username":"lead1","password":"correct-horse"}`))
	if rec.Code != 200 {
		t.Fatalf("login status %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hash") || strings.Contains(rec.Body.String(), "$2a$") {
		t.Fatal("login response leaks password hash")
	}
	setCookie := rec.Header().Get("Set-Cookie")
	for _, attr := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Max-Age=28800", "Path=/"} {
		if !strings.Contains(setCookie, attr) {
			t.Errorf("Set-Cookie %q missing %s", setCookie, attr)
		}
	}

	me := serve(h, req("GET", "/api/auth/me", "", withCookie(sessionCookie(t, rec))))
	if me.Code != 200 {
		t.Fatalf("me status %d", me.Code)
	}
	var body struct {
		Username string   `json:"username"`
		Roles    []string `json:"roles"`
	}
	_ = json.Unmarshal(me.Body.Bytes(), &body)
	if body.Username != "lead1" || len(body.Roles) != 2 {
		t.Errorf("me = %s", me.Body)
	}
}

func TestMeRequiresValidCookie(t *testing.T) {
	svc, _ := newAuthEnv()
	h := newAuthRouter(svc)
	if rec := serve(h, req("GET", "/api/auth/me", "")); rec.Code != 401 {
		t.Errorf("no cookie: %d", rec.Code)
	}
	bad := serve(h, req("GET", "/api/auth/me", "", withCookie(&http.Cookie{Name: auth.CookieName, Value: "garbage"})))
	if bad.Code != 401 {
		t.Errorf("bad cookie: %d", bad.Code)
	}
	if !strings.Contains(bad.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("bad cookie should be cleared, got %q", bad.Header().Get("Set-Cookie"))
	}
}

// Identity must come only from the verified cookie; nothing in the request
// can change who the caller is or what roles they have.
func TestIdentityCannotBeSpoofedFromRequest(t *testing.T) {
	svc, users := newAuthEnv()
	h := newAuthRouter(svc)
	tok, _, _ := svc.Tokens.Issue(users["creator1"])
	c := &http.Cookie{Name: auth.CookieName, Value: tok}

	rec := serve(h, req("GET", "/api/auth/me?user_id="+leadID+"&roles=approver", "", withCookie(c), func(r *http.Request) {
		r.Header.Set("X-User-ID", leadID)
		r.Header.Set("X-User-Roles", "approver")
		r.Header.Set("Authorization", "Bearer something-else")
	}))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"creator1"`) ||
		strings.Contains(rec.Body.String(), "approver") {
		t.Fatalf("identity spoofed: %s", rec.Body)
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	svc, _ := newAuthEnv()
	rec := serve(newAuthRouter(svc), req("POST", "/api/auth/logout", ""))
	if rec.Code != 204 {
		t.Fatalf("status %d", rec.Code)
	}
	sc := rec.Header().Get("Set-Cookie")
	if !strings.Contains(sc, auth.CookieName+"=;") || !strings.Contains(sc, "Max-Age=0") {
		t.Errorf("Set-Cookie = %q", sc)
	}
}

func TestStateChangingRequestsNeedCSRFHeader(t *testing.T) {
	svc, _ := newAuthEnv()
	r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"username":"lead1","password":"correct-horse"}`))
	r.Header.Set("Content-Type", "application/json")
	if rec := serve(newAuthRouter(svc), r); rec.Code != 403 {
		t.Fatalf("status %d, want 403", rec.Code)
	}
}

func TestLoginRejectsMalformedBodies(t *testing.T) {
	svc, _ := newAuthEnv()
	h := newAuthRouter(svc)
	cases := map[string]struct {
		body, ctype string
		want        int
	}{
		"form encoded":  {"username=lead1&password=x", "application/x-www-form-urlencoded", 415},
		"unknown field": {`{"username":"lead1","password":"x","role":"approver"}`, "application/json", 400},
		"missing pass":  {`{"username":"lead1"}`, "application/json", 400},
		"too large":     {`{"username":"` + strings.Repeat("a", 5000) + `","password":"x"}`, "application/json", 413},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := req("POST", "/api/auth/login", c.body)
			r.Header.Set("Content-Type", c.ctype)
			if rec := serve(h, r); rec.Code != c.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
		})
	}
}

func TestRequireRole(t *testing.T) {
	svc, users := newAuthEnv()
	r := chi.NewRouter()
	r.Use(middleware.RequireAuth(svc))
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }
	r.With(middleware.RequireRole(domain.RoleApprover)).Get("/approve", ok)
	r.With(middleware.RequireRole(domain.RoleCreator)).Get("/create", ok)

	cookieFor := func(u domain.User) *http.Cookie {
		tok, _, _ := svc.Tokens.Issue(u)
		return &http.Cookie{Name: auth.CookieName, Value: tok}
	}
	creator, lead := cookieFor(users["creator1"]), cookieFor(users["lead1"])

	cases := []struct {
		name   string
		path   string
		cookie *http.Cookie
		want   int
	}{
		{"creator on approver route", "/approve", creator, 403},
		{"creator on creator route", "/create", creator, 200},
		{"lead on approver route", "/approve", lead, 200},
		{"lead on creator route", "/create", lead, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if rec := serve(r, req("GET", c.path, "", withCookie(c.cookie))); rec.Code != c.want {
				t.Fatalf("status %d, want %d", rec.Code, c.want)
			}
		})
	}

	// RequireRole without RequireAuth fails closed.
	bare := chi.NewRouter()
	bare.With(middleware.RequireRole(domain.RoleCreator)).Get("/x", ok)
	if rec := serve(bare, req("GET", "/x", "")); rec.Code != 401 {
		t.Errorf("unauthenticated RequireRole: %d", rec.Code)
	}
}
