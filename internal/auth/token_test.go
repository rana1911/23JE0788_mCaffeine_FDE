package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/rana1911/23JE0788_mCaffeine_FDE/internal/domain"
)

const testSecret = "0123456789abcdef0123456789abcdef"

var testUser = domain.User{ID: "11111111-1111-1111-1111-111111111111", Username: "lead1",
	Roles: []domain.Role{domain.RoleCreator, domain.RoleApprover}}

func validClaims(now time.Time) Claims {
	return Claims{
		Username: "lead1",
		Roles:    []domain.Role{domain.RoleApprover},
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   testUser.ID,
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings{audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	}
}

func TestIssueVerifyRoundTrip(t *testing.T) {
	tk := NewTokens(testSecret)
	s, exp, err := tk.Issue(testUser)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(exp); d < 8*time.Hour-time.Minute || d > 8*time.Hour {
		t.Errorf("expiry %v from now, want 8h", d)
	}
	c, err := tk.Verify(s)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != testUser.ID || len(c.Roles) != 2 {
		t.Errorf("claims = %+v", c)
	}
}

func TestVerifyRejectsOtherAlgorithms(t *testing.T) {
	now := time.Now()
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	ecKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	sign := func(m jwt.SigningMethod, key any) string {
		s, err := jwt.NewWithClaims(m, validClaims(now)).SignedString(key)
		if err != nil {
			t.Fatalf("sign %s: %v", m.Alg(), err)
		}
		return s
	}

	cases := map[string]string{
		"none":  sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType),
		"HS384": sign(jwt.SigningMethodHS384, []byte(testSecret)),
		"HS512": sign(jwt.SigningMethodHS512, []byte(testSecret)),
		"RS256": sign(jwt.SigningMethodRS256, rsaKey),
		"ES256": sign(jwt.SigningMethodES256, ecKey),
		"PS256": sign(jwt.SigningMethodPS256, rsaKey),
	}
	tk := NewTokens(testSecret)
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := tk.Verify(tok); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("token with alg %s accepted (err=%v)", name, err)
			}
		})
	}
}

// A valid HS256 signature with the header relabelled to another algorithm
// must not verify.
func TestVerifyRejectsAlgHeaderSwap(t *testing.T) {
	tk := NewTokens(testSecret)
	s, _, _ := tk.Issue(testUser)
	parts := strings.Split(s, ".")
	parts[0] = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	if _, err := tk.Verify(strings.Join(parts, ".")); err == nil {
		t.Fatal("alg-swapped token accepted")
	}
}

func TestVerifyRejectsBadClaims(t *testing.T) {
	now := time.Now()
	hs := func(mod func(*Claims), secret string) string {
		c := validClaims(now)
		mod(&c)
		s, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(secret))
		return s
	}
	cases := map[string]string{
		"wrong secret":   hs(func(*Claims) {}, "another-secret-another-secret-xx"),
		"expired":        hs(func(c *Claims) { c.ExpiresAt = jwt.NewNumericDate(now.Add(-time.Minute)) }, testSecret),
		"no expiry":      hs(func(c *Claims) { c.ExpiresAt = nil }, testSecret),
		"wrong issuer":   hs(func(c *Claims) { c.Issuer = "someone-else" }, testSecret),
		"wrong audience": hs(func(c *Claims) { c.Audience = jwt.ClaimStrings{"other"} }, testSecret),
		"future iat":     hs(func(c *Claims) { c.IssuedAt = jwt.NewNumericDate(now.Add(time.Hour)) }, testSecret),
		"no subject":     hs(func(c *Claims) { c.Subject = "" }, testSecret),
		"garbage":        "not.a.jwt",
	}
	tk := NewTokens(testSecret)
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := tk.Verify(tok); !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("accepted (err=%v)", err)
			}
		})
	}
}

func TestTamperedPayloadRejected(t *testing.T) {
	tk := NewTokens(testSecret)
	s, _, _ := tk.Issue(domain.User{ID: testUser.ID, Username: "creator1", Roles: []domain.Role{domain.RoleCreator}})
	parts := strings.Split(s, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	forged := strings.Replace(string(payload), `"creator"`, `"approver"`, 1)
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(forged))
	if _, err := tk.Verify(strings.Join(parts, ".")); err == nil {
		t.Fatal("tampered token accepted")
	}
}

func TestCookieAttributes(t *testing.T) {
	c := SessionCookie("tok", time.Now().Add(SessionTTL))
	if !c.HttpOnly || !c.Secure || c.SameSite != 2 /* Lax */ || c.Path != "/" || c.MaxAge != 8*3600 {
		t.Errorf("cookie = %+v", c)
	}
	cl := ClearedSessionCookie()
	if cl.MaxAge >= 0 || cl.Value != "" {
		t.Errorf("cleared cookie = %+v", cl)
	}
}
