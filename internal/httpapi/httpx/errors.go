// Package httpx holds HTTP plumbing shared by middleware, handlers and the
// router: the API error type, the central error writer, JSON helpers and
// request-scoped context values.
package httpx

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is an error that is safe to show to API clients. Message is the only
// text that ever reaches the client; Err is the internal cause and is logged
// only.
type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string // optional per-field validation messages
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

func BadRequest(msg string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: "bad_request", Message: msg}
}

func Unauthorized() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "authentication required"}
}

func Forbidden() *Error {
	return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: "you do not have permission to do this"}
}

func NotFound() *Error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Message: "resource not found"}
}

func MethodNotAllowed() *Error {
	return &Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "method not allowed"}
}

func Conflict(msg string) *Error {
	return &Error{Status: http.StatusConflict, Code: "conflict", Message: msg}
}

func Validation(fields map[string]string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "validation failed", Fields: fields}
}

func Unavailable(msg string) *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: msg}
}

// Internal wraps an unexpected error. The client sees only a generic message.
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "internal server error", Err: err}
}

// AsError converts any error into a client-safe *Error. Errors that are not
// already *Error become 500s, so raw SQL/driver errors can never leak.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal(err)
}
