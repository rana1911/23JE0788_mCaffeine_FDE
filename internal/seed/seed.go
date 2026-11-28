// Package seed defines the initial user accounts. Passwords come only from
// environment variables; nothing secret is stored in the repository.
package seed

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/auth"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/store"
)

type account struct {
	username    string
	displayName string
	roles       []domain.Role
	passwordEnv string
}

var accounts = []account{
	{"creator1", "Creator One", []domain.Role{domain.RoleCreator}, "SEED_PASSWORD_CREATOR1"},
	{"creator2", "Creator Two", []domain.Role{domain.RoleCreator}, "SEED_PASSWORD_CREATOR2"},
	{"approver1", "Approver One", []domain.Role{domain.RoleApprover}, "SEED_PASSWORD_APPROVER1"},
	{"lead1", "Team Lead", []domain.Role{domain.RoleCreator, domain.RoleApprover}, "SEED_PASSWORD_LEAD1"},
}

// Users builds the seed list, validating every password variable up front so
// a partial seed never runs. Errors name the variable, never its value.
func Users(getenv func(string) string) ([]store.SeedUser, error) {
	var errs []error
	out := make([]store.SeedUser, 0, len(accounts))
	for _, a := range accounts {
		pw := getenv(a.passwordEnv)
		switch {
		case strings.TrimSpace(pw) == "":
			errs = append(errs, fmt.Errorf("%s is required", a.passwordEnv))
		case len(pw) < auth.MinPasswordLen:
			errs = append(errs, fmt.Errorf("%s must be at least %d characters", a.passwordEnv, auth.MinPasswordLen))
		case len(pw) > auth.MaxPasswordBytes:
			errs = append(errs, fmt.Errorf("%s must be at most %d bytes", a.passwordEnv, auth.MaxPasswordBytes))
		}
		out = append(out, store.SeedUser{Username: a.username, DisplayName: a.displayName, Roles: a.roles, Password: pw})
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid seed configuration: %w", errors.Join(errs...))
	}
	return out, nil
}

type Outcome struct {
	Username string
	Result   store.SeedResult
}

// Run ensures every seed user exists with the configured roles and password.
// Safe to run any number of times.
func Run(ctx context.Context, db *store.DB, users []store.SeedUser) ([]Outcome, error) {
	var out []Outcome
	for _, u := range users {
		res, err := db.EnsureSeedUser(ctx, auth.Bcrypt{}, u)
		if err != nil {
			return out, fmt.Errorf("seed %s: %w", u.Username, err)
		}
		out = append(out, Outcome{Username: u.Username, Result: res})
	}
	return out, nil
}
