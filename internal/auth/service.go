package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

// UserStore is the subset of store.DB the auth service needs.
type UserStore interface {
	UserByUsername(ctx context.Context, username string) (domain.User, error)
	UserByID(ctx context.Context, id string) (domain.User, error)
}

type Service struct {
	Users  UserStore
	Tokens *Tokens
	Hasher Bcrypt
	Log    *slog.Logger
}

type Session struct {
	User    domain.User
	Token   string
	Expires time.Time
}

// Login verifies credentials. Every failure (unknown user, wrong password,
// inactive account, over-long password) returns domain.ErrInvalidCredentials
// and costs one bcrypt comparison, so neither the response nor its timing
// reveals which usernames exist.
func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	username = strings.ToLower(strings.TrimSpace(username))

	u, err := s.Users.UserByUsername(ctx, username)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		burnCompare(password)
		s.Log.InfoContext(ctx, "login failed", slog.String("username", username), slog.String("reason", "unknown_user"))
		return Session{}, domain.ErrInvalidCredentials
	case err != nil:
		return Session{}, fmt.Errorf("load user: %w", err)
	}

	if !s.Hasher.Matches(u.PasswordHash, password) {
		s.Log.InfoContext(ctx, "login failed", slog.String("username", username), slog.String("reason", "bad_password"))
		return Session{}, domain.ErrInvalidCredentials
	}
	if !u.IsActive {
		s.Log.InfoContext(ctx, "login failed", slog.String("username", username), slog.String("reason", "inactive"))
		return Session{}, domain.ErrInvalidCredentials
	}

	token, exp, err := s.Tokens.Issue(u)
	if err != nil {
		return Session{}, err
	}
	s.Log.InfoContext(ctx, "login succeeded", slog.String("user_id", u.ID), slog.String("username", u.Username))
	return Session{User: u, Token: token, Expires: exp}, nil
}

// Authenticate turns a raw session token into the acting user.
//
// Identity comes only from the verified token's subject. Permissions are the
// roles in the verified token, intersected with the user's current roles in
// the database: a token can never grant more than it was issued with, and a
// role removed (or an account deactivated) takes effect immediately instead
// of after the 8-hour expiry.
func (s *Service) Authenticate(ctx context.Context, token string) (domain.User, error) {
	claims, err := s.Tokens.Verify(token)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.Users.UserByID(ctx, claims.Subject)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, fmt.Errorf("%w: user no longer exists", ErrInvalidToken)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("load user: %w", err)
	}
	if !u.IsActive {
		return domain.User{}, fmt.Errorf("%w: user inactive", ErrInvalidToken)
	}
	u.Roles = domain.IntersectRoles(claims.Roles, u.Roles)
	u.PasswordHash = ""
	return u, nil
}
