package auth

import (
	"net/http"
	"time"
)

const CookieName = "po_session"

// SessionCookie builds the auth cookie. HttpOnly keeps it away from JS,
// Secure keeps it off plain HTTP (browsers treat http://localhost as secure,
// so local dev still works), and SameSite=Lax stops it being sent on
// cross-site POSTs.
func SessionCookie(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}

// ClearedSessionCookie expires the auth cookie immediately.
func ClearedSessionCookie() *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}
