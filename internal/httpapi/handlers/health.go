// Package handlers contains HTTP handlers. Handlers decode input, call one
// service method and encode the result; they hold no SQL or business rules.
package handlers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
)

// DBChecker is satisfied by *store.DB.
type DBChecker interface {
	Check(ctx context.Context) error
}

type Health struct {
	DB      DBChecker
	Timeout time.Duration // defaults to 2s
}

type healthResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

// ServeHTTP runs SELECT 1 with a timeout: 200 if it succeeds, 503 otherwise.
func (h Health) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	httpx.HandlerFunc(h.handle).ServeHTTP(w, r)
}

func (h Health) handle(w http.ResponseWriter, r *http.Request) error {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	if err := h.DB.Check(ctx); err != nil {
		e := httpx.Unavailable("database unreachable")
		e.Err = fmt.Errorf("health check: %w", err)
		return e
	}
	httpx.WriteJSON(w, r, http.StatusOK, healthResponse{Status: "ok", Database: "ok"})
	return nil
}
