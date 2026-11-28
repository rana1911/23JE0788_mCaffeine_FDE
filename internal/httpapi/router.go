// Package httpapi wires routes and middleware together.
package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/handlers"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/middleware"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/web"
)

// AuthService is satisfied by *auth.Service.
type AuthService interface {
	handlers.LoginService
	middleware.Authenticator
}

type Deps struct {
	Logger *slog.Logger
	DB     handlers.DBChecker
	Auth   AuthService
	Static fs.FS // built frontend (web.DistFS())
}

func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()

	// Order matters: RequestID first so everything logs with it; AccessLog
	// outside Recover so a recovered panic is logged as a 500.
	r.Use(middleware.RequestID(d.Logger))
	r.Use(middleware.AccessLog)
	r.Use(middleware.Recover)
	r.Use(middleware.SecurityHeaders)

	health := handlers.Health{DB: d.DB}
	r.Method(http.MethodGet, "/health", health)
	r.Method(http.MethodHead, "/health", health)

	authH := handlers.Auth{Svc: d.Auth}
	requireAuth := middleware.RequireAuth(d.Auth)

	r.Route("/api", func(api chi.Router) {
		api.Use(middleware.RequireCSRFHeader)
		api.NotFound(jsonNotFound)
		api.MethodNotAllowed(jsonMethodNotAllowed)

		// Public.
		api.Method(http.MethodPost, "/auth/login", httpx.HandlerFunc(authH.Login))
		api.Method(http.MethodPost, "/auth/logout", httpx.HandlerFunc(authH.Logout))

		// Authenticated. Identity and roles come only from the verified cookie.
		api.Group(func(p chi.Router) {
			p.Use(requireAuth)
			p.Method(http.MethodGet, "/auth/me", httpx.HandlerFunc(authH.Me))

			// Role-gated groups for upcoming PO routes, e.g.:
			//   p.With(middleware.RequireRole(domain.RoleCreator)).Post("/pos", ...)
			//   p.With(middleware.RequireRole(domain.RoleApprover)).Post("/pos/{id}/approve", ...)
		})
	})

	spa := web.NewSPA(d.Static, http.HandlerFunc(http.NotFound))
	if !spa.Built() {
		d.Logger.Warn("frontend build not embedded; only API routes will work")
	}
	r.NotFound(spa.ServeHTTP)
	r.MethodNotAllowed(jsonMethodNotAllowed)

	return r
}

func jsonNotFound(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, httpx.NotFound())
}

func jsonMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, httpx.MethodNotAllowed())
}
