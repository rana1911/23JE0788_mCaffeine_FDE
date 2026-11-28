package httpx

import (
	"context"
	"log/slog"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

type ctxKey int

const (
	requestIDKey ctxKey = iota
	loggerKey
	principalKey
)

// WithPrincipal stores the authenticated user. Only the auth middleware
// calls this, after verifying the session token.
func WithPrincipal(ctx context.Context, u domain.User) context.Context {
	return context.WithValue(ctx, principalKey, u)
}

// Principal returns the authenticated user set by the auth middleware. This
// is the only source of identity and roles for handlers and services.
func Principal(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(principalKey).(domain.User)
	return u, ok
}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, l)
}

// Logger returns the request-scoped logger (already tagged with request_id),
// or slog.Default() outside a request.
func Logger(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
