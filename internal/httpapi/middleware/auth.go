package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/auth"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
)

// Authenticator is satisfied by *auth.Service.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (domain.User, error)
}

// RequireAuth rejects requests without a valid session cookie with 401 and
// otherwise stores the verified user in the context. Identity is read only
// from the cookie's verified token: no header, query parameter or body field
// can influence who the caller is.
func RequireAuth(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(auth.CookieName)
			if err != nil || c.Value == "" {
				httpx.WriteError(w, r, httpx.Unauthorized())
				return
			}
			u, err := a.Authenticate(r.Context(), c.Value)
			if err != nil {
				if errors.Is(err, auth.ErrInvalidToken) {
					httpx.Logger(r.Context()).Info("session rejected", slog.Any("reason", err))
					// Clear the bad cookie so the browser stops sending it.
					http.SetCookie(w, auth.ClearedSessionCookie())
					httpx.WriteError(w, r, httpx.Unauthorized())
					return
				}
				httpx.WriteError(w, r, httpx.Internal(err))
				return
			}
			ctx := httpx.WithPrincipal(r.Context(), u)
			ctx = httpx.WithLogger(ctx, httpx.Logger(ctx).With(slog.String("user_id", u.ID)))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireRole allows the request if the authenticated user has at least one
// of the given roles; otherwise 403. Must be mounted after RequireAuth.
func RequireRole(roles ...domain.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := httpx.Principal(r.Context())
			if !ok {
				// Misconfigured route (RequireRole without RequireAuth): fail closed.
				httpx.WriteError(w, r, httpx.Unauthorized())
				return
			}
			for _, role := range roles {
				if u.HasRole(role) {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.WriteError(w, r, httpx.Forbidden())
		})
	}
}

// RequireCSRFHeader rejects state-changing requests that lack the
// X-Requested-With header. Browsers cannot attach custom headers to
// cross-site form posts, and a cross-origin fetch with one triggers a CORS
// preflight we never approve. Complements SameSite=Lax.
func RequireCSRFHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-Requested-With") == "" {
				e := httpx.Forbidden()
				e.Code = "csrf_header_missing"
				e.Message = "missing X-Requested-With header"
				httpx.WriteError(w, r, e)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
