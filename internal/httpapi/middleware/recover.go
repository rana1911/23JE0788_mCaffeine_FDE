package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
)

// Recover turns a panic into a logged error and a generic 500 response. The
// stack trace goes to the logs only, never to the client.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec) // let net/http abort the connection as intended
			}
			httpx.Logger(r.Context()).Error("panic recovered",
				slog.Any("panic", rec),
				slog.String("stack", string(debug.Stack())),
			)
			// If the handler already started the response we cannot replace it.
			if ww, ok := w.(chimw.WrapResponseWriter); ok && ww.Status() != 0 {
				return
			}
			httpx.WriteError(w, r, httpx.Internal(fmt.Errorf("panic: %v", rec)))
		}()
		next.ServeHTTP(w, r)
	})
}
