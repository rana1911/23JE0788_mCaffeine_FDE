// Package middleware contains the HTTP middleware chain.
package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
)

const RequestIDHeader = "X-Request-ID"

// Accept an upstream ID only if it is short and boring, so it cannot be used
// to inject content into logs or response headers.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// RequestID assigns every request an ID (reusing a well-formed incoming
// X-Request-ID), echoes it in the response, and stores both the ID and a
// logger tagged with it in the request context.
func RequestID(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(RequestIDHeader)
			if !validRequestID.MatchString(id) {
				id = newID()
			}
			w.Header().Set(RequestIDHeader, id)
			ctx := httpx.WithRequestID(r.Context(), id)
			ctx = httpx.WithLogger(ctx, base.With(slog.String("request_id", id)))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error on supported platforms
	return hex.EncodeToString(b[:])
}
