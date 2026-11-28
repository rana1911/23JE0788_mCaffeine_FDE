// Package domain holds plain types shared across layers. It has no
// dependencies on HTTP, SQL or any other infrastructure.
package domain

import "slices"

type Role string

const (
	RoleCreator  Role = "creator"
	RoleApprover Role = "approver"
)

func (r Role) Valid() bool { return r == RoleCreator || r == RoleApprover }

type User struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Roles        []Role
	IsActive     bool
}

func (u User) HasRole(r Role) bool { return slices.Contains(u.Roles, r) }

// IntersectRoles returns the roles present in both a and b, in a's order.
func IntersectRoles(a, b []Role) []Role {
	out := make([]Role, 0, len(a))
	for _, r := range a {
		if slices.Contains(b, r) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}
