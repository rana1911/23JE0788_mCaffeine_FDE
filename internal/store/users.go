package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

const userColumns = `id::text, username, display_name, password_hash, roles, is_active`

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	var roles []string
	if err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &roles, &u.IsActive); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	u.Roles = make([]domain.Role, len(roles))
	for i, r := range roles {
		u.Roles[i] = domain.Role(r)
	}
	return u, nil
}

func (db *DB) UserByUsername(ctx context.Context, username string) (domain.User, error) {
	return scanUser(db.Pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM app.users WHERE username = $1`, username))
}

// UserByID returns domain.ErrNotFound for unknown or malformed IDs.
func (db *DB) UserByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(db.Pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM app.users
		 WHERE id = CASE WHEN $1 ~* '^[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}$' THEN $1::uuid END`, id))
}

// SeedUser describes a user the seed command should ensure exists.
type SeedUser struct {
	Username    string
	DisplayName string
	Roles       []domain.Role
	Password    string
}

type SeedResult string

const (
	SeedCreated   SeedResult = "created"
	SeedUpdated   SeedResult = "updated"
	SeedUnchanged SeedResult = "unchanged"
)

// PasswordHasher abstracts bcrypt so store does not import auth.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Matches(hash, password string) bool
}

// EnsureSeedUser creates or reconciles one user. It is idempotent: if the
// stored row already has the same display name, roles, active flag and a
// hash matching the password, nothing is written. The row is locked for the
// duration, so concurrent seeds cannot interleave.
func (db *DB) EnsureSeedUser(ctx context.Context, h PasswordHasher, s SeedUser) (SeedResult, error) {
	roles := make([]string, len(s.Roles))
	for i, r := range s.Roles {
		roles[i] = string(r)
	}

	var result SeedResult
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		existing, err := scanUser(tx.QueryRow(ctx,
			`SELECT `+userColumns+` FROM app.users WHERE username = $1 FOR UPDATE`, s.Username))
		switch {
		case errors.Is(err, domain.ErrNotFound):
			hash, err := h.Hash(s.Password)
			if err != nil {
				return err
			}
			// ON CONFLICT DO NOTHING covers a concurrent seed inserting first.
			tag, err := tx.Exec(ctx,
				`INSERT INTO app.users (username, display_name, password_hash, roles)
				 VALUES ($1, $2, $3, $4) ON CONFLICT (username) DO NOTHING`,
				s.Username, s.DisplayName, hash, roles)
			if err != nil {
				return fmt.Errorf("insert user %s: %w", s.Username, err)
			}
			result = SeedCreated
			if tag.RowsAffected() == 0 {
				result = SeedUnchanged
			}
			return nil
		case err != nil:
			return err
		}

		sameRoles := len(existing.Roles) == len(s.Roles) &&
			len(domain.IntersectRoles(existing.Roles, s.Roles)) == len(s.Roles)
		samePassword := h.Matches(existing.PasswordHash, s.Password)
		if sameRoles && samePassword && existing.DisplayName == s.DisplayName && existing.IsActive {
			result = SeedUnchanged
			return nil
		}

		hash := existing.PasswordHash
		if !samePassword {
			if hash, err = h.Hash(s.Password); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx,
			`UPDATE app.users SET display_name = $2, password_hash = $3, roles = $4, is_active = true
			 WHERE username = $1`,
			s.Username, s.DisplayName, hash, roles); err != nil {
			return fmt.Errorf("update user %s: %w", s.Username, err)
		}
		result = SeedUpdated
		return nil
	})
	return result, err
}
