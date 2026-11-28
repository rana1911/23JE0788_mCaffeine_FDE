package domain

import "errors"

var (
	// ErrNotFound means the requested record does not exist (or the caller may
	// not know it exists).
	ErrNotFound = errors.New("not found")

	// ErrInvalidCredentials is the single error returned for every failed
	// login: unknown user, wrong password and inactive account alike.
	ErrInvalidCredentials = errors.New("invalid credentials")
)
