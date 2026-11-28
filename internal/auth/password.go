// Package auth handles password hashing, session tokens and the login flow.
package auth

import (
	"errors"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

const (
	BcryptCost = 12
	// bcrypt only uses the first 72 bytes. GenerateFromPassword rejects longer
	// input, but CompareHashAndPassword silently truncates, so we enforce the
	// limit ourselves on both paths.
	MaxPasswordBytes = 72
	MinPasswordLen   = 8
)

var ErrPasswordTooLong = errors.New("password exceeds 72 bytes")

// Bcrypt implements store.PasswordHasher.
type Bcrypt struct{}

func (Bcrypt) Hash(password string) (string, error) {
	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	return string(h), err
}

func (Bcrypt) Matches(hash, password string) bool {
	if len(password) > MaxPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

// WarmUp precomputes the dummy hash used for unknown-user logins. Call it at
// startup so the first such login is not measurably slower than the rest.
func WarmUp() {
	dummyOnce.Do(func() {
		dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), BcryptCost)
	})
}

// burnCompare spends the same time as a real comparison, so a login for an
// unknown user takes as long as one with a wrong password.
func burnCompare(password string) {
	WarmUp()
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
}
