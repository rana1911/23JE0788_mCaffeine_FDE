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

type Deps struct {
	Logger *slog.Logger
	DB     handlers.DBChecker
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

	r.Route("/api", func(api chi.Router) {
		// Feature routes are added here in later steps.
		api.NotFound(jsonNotFound)
		api.MethodNotAllowed(jsonMethodNotAllowed)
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
