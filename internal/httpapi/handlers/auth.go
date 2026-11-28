package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/auth"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/httpapi/httpx"
)

// LoginService is satisfied by *auth.Service.
type LoginService interface {
	Login(ctx context.Context, username, password string) (auth.Session, error)
}

type Auth struct {
	Svc LoginService
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// UserResponse is the public view of a user. It never includes the hash.
type UserResponse struct {
	ID          string        `json:"id"`
	Username    string        `json:"username"`
	DisplayName string        `json:"display_name"`
	Roles       []domain.Role `json:"roles"`
}

func toUserResponse(u domain.User) UserResponse {
	roles := u.Roles
	if roles == nil {
		roles = []domain.Role{}
	}
	return UserResponse{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Roles: roles}
}

// invalidCredentials is the one response for every failed login.
func invalidCredentials() *httpx.Error {
	return &httpx.Error{Status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "invalid username or password"}
}

// Login: POST /api/auth/login {username, password}
func (h Auth) Login(w http.ResponseWriter, r *http.Request) error {
	var req loginRequest
	if err := httpx.DecodeJSON(w, r, &req, 4<<10); err != nil {
		return err
	}
	if req.Username == "" || req.Password == "" {
		return httpx.BadRequest("username and password are required")
	}

	sess, err := h.Svc.Login(r.Context(), req.Username, req.Password)
	if errors.Is(err, domain.ErrInvalidCredentials) {
		return invalidCredentials()
	}
	if err != nil {
		return err
	}
	http.SetCookie(w, auth.SessionCookie(sess.Token, sess.Expires))
	httpx.WriteJSON(w, r, http.StatusOK, toUserResponse(sess.User))
	return nil
}

// Logout: POST /api/auth/logout. Always succeeds and clears the cookie;
// works without a valid session so a stale cookie can always be removed.
// (JWTs are stateless, so an already-copied token stays valid until expiry.)
func (h Auth) Logout(w http.ResponseWriter, r *http.Request) error {
	http.SetCookie(w, auth.ClearedSessionCookie())
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Me: GET /api/auth/me (behind RequireAuth).
func (h Auth) Me(w http.ResponseWriter, r *http.Request) error {
	u, ok := httpx.Principal(r.Context())
	if !ok {
		return httpx.Unauthorized()
	}
	httpx.WriteJSON(w, r, http.StatusOK, toUserResponse(u))
	return nil
}
