package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

type fakeUsers map[string]domain.User // keyed by username

func (f fakeUsers) UserByUsername(_ context.Context, name string) (domain.User, error) {
	if u, ok := f[name]; ok {
		return u, nil
	}
	return domain.User{}, domain.ErrNotFound
}

func (f fakeUsers) UserByID(_ context.Context, id string) (domain.User, error) {
	for _, u := range f {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func newService(t *testing.T) (*Service, fakeUsers) {
	t.Helper()
	hash, err := Bcrypt{}.Hash("correct-horse")
	if err != nil {
		t.Fatal(err)
	}
	users := fakeUsers{
		"lead1": {ID: "11111111-1111-1111-1111-111111111111", Username: "lead1", PasswordHash: hash,
			Roles: []domain.Role{domain.RoleCreator, domain.RoleApprover}, IsActive: true},
		"gone1": {ID: "22222222-2222-2222-2222-222222222222", Username: "gone1", PasswordHash: hash,
			Roles: []domain.Role{domain.RoleCreator}, IsActive: false},
	}
	return &Service{Users: users, Tokens: NewTokens(testSecret), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, users
}

func TestBcryptCost(t *testing.T) {
	h, _ := Bcrypt{}.Hash("password1")
	if !strings.HasPrefix(h, "$2a$12$") {
		t.Fatalf("hash %q is not bcrypt cost 12", h)
	}
}

func TestLoginFailuresAreIndistinguishable(t *testing.T) {
	svc, _ := newService(t)
	cases := map[string][2]string{
		"unknown user":   {"nobody", "correct-horse"},
		"wrong password": {"lead1", "wrong-horse"},
		"inactive user":  {"gone1", "correct-horse"},
		"over 72 bytes":  {"lead1", "correct-horse" + strings.Repeat("x", 80)},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Login(context.Background(), c[0], c[1])
			if err != domain.ErrInvalidCredentials {
				t.Fatalf("err = %v, want exactly ErrInvalidCredentials", err)
			}
		})
	}
}

// bcrypt truncates at 72 bytes; a password sharing the first 72 bytes of the
// real one must not log in.
func TestLongPasswordPrefixDoesNotMatch(t *testing.T) {
	long := strings.Repeat("a", 72)
	hash, err := Bcrypt{}.Hash(long)
	if err != nil {
		t.Fatal(err)
	}
	if (Bcrypt{}).Matches(hash, long+"suffix") {
		t.Fatal("password longer than 72 bytes matched by prefix")
	}
}

func TestLoginSuccessNormalisesUsername(t *testing.T) {
	svc, _ := newService(t)
	sess, err := svc.Login(context.Background(), "  LEAD1 ", "correct-horse")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Token == "" || sess.User.Username != "lead1" {
		t.Fatalf("session = %+v", sess)
	}
}

func TestAuthenticateIntersectsRoles(t *testing.T) {
	svc, users := newService(t)
	tok, _, _ := svc.Tokens.Issue(users["lead1"])

	u, err := svc.Authenticate(context.Background(), tok)
	if err != nil || len(u.Roles) != 2 || u.PasswordHash != "" {
		t.Fatalf("user = %+v err = %v", u, err)
	}

	// Approver role revoked in the DB after the token was issued.
	lead := users["lead1"]
	lead.Roles = []domain.Role{domain.RoleCreator}
	users["lead1"] = lead
	u, _ = svc.Authenticate(context.Background(), tok)
	if u.HasRole(domain.RoleApprover) {
		t.Error("revoked role still effective")
	}

	// A token issued with fewer roles never gains roles from the DB.
	lead.Roles = []domain.Role{domain.RoleCreator, domain.RoleApprover}
	users["lead1"] = lead
	creatorOnly, _, _ := svc.Tokens.Issue(domain.User{ID: lead.ID, Username: "lead1", Roles: []domain.Role{domain.RoleCreator}})
	u, _ = svc.Authenticate(context.Background(), creatorOnly)
	if u.HasRole(domain.RoleApprover) {
		t.Error("token gained a role it was not issued with")
	}
}

func TestAuthenticateRejectsInactiveAndDeleted(t *testing.T) {
	svc, users := newService(t)
	inactiveTok, _, _ := svc.Tokens.Issue(users["gone1"])
	if _, err := svc.Authenticate(context.Background(), inactiveTok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("inactive: err = %v", err)
	}
	deletedTok, _, _ := svc.Tokens.Issue(domain.User{ID: "33333333-3333-3333-3333-333333333333", Username: "ghost"})
	if _, err := svc.Authenticate(context.Background(), deletedTok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("deleted: err = %v", err)
	}
}
