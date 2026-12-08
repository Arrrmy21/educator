package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"educator/core/internal/user"
)

var testSecret = []byte("test-secret-that-is-at-least-32-bytes-long")

func fixedIssuer(now time.Time) *TokenIssuer {
	ti := NewTokenIssuer(testSecret, 15*time.Minute)
	ti.now = func() time.Time { return now }
	return ti
}

func TestTokenRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	ti := fixedIssuer(now)

	tok, err := ti.Issue("user-1", user.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if tok.ExpiresIn != 15*time.Minute {
		t.Errorf("ExpiresIn = %v, want 15m", tok.ExpiresIn)
	}

	claims, err := ti.Parse(tok.Token)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if claims.Subject != "user-1" || claims.Role != user.RoleAdmin || claims.Issuer != "educator-core" {
		t.Errorf("claims = %+v", claims)
	}
	if !claims.IssuedAt.Equal(now) || !claims.ExpiresAt.Equal(now.Add(15*time.Minute)) {
		t.Errorf("iat = %v, exp = %v", claims.IssuedAt, claims.ExpiresAt)
	}
}

func TestParseRejects(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	ti := fixedIssuer(now)
	valid, err := ti.Issue("user-1", user.RoleStudent)
	if err != nil {
		t.Fatal(err)
	}

	sign := func(method jwt.SigningMethod, key any, claims Claims) string {
		t.Helper()
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base := Claims{Role: user.RoleStudent, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "educator-core", Subject: "user-1",
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
	}}
	with := func(edit func(*Claims)) Claims { c := base; edit(&c); return c }

	tests := []struct {
		name  string
		token string
		parse *TokenIssuer
	}{
		{name: "expired", token: valid.Token, parse: fixedIssuer(now.Add(16 * time.Minute))},
		{name: "wrong secret", token: sign(jwt.SigningMethodHS256, []byte("another-secret-another-secret-123"), base), parse: ti},
		{name: "alg none", token: sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, base), parse: ti},
		{name: "other HMAC alg", token: sign(jwt.SigningMethodHS512, testSecret, base), parse: ti},
		{name: "wrong issuer", token: sign(jwt.SigningMethodHS256, testSecret, with(func(c *Claims) { c.Issuer = "evil" })), parse: ti},
		{name: "no expiry", token: sign(jwt.SigningMethodHS256, testSecret, with(func(c *Claims) { c.ExpiresAt = nil })), parse: ti},
		{name: "no subject", token: sign(jwt.SigningMethodHS256, testSecret, with(func(c *Claims) { c.Subject = "" })), parse: ti},
		{name: "no role", token: sign(jwt.SigningMethodHS256, testSecret, with(func(c *Claims) { c.Role = "" })), parse: ti},
		{name: "tampered payload", token: tamper(valid.Token), parse: ti},
		{name: "garbage", token: "not-a-jwt", parse: ti},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.parse.Parse(tt.token); !errors.Is(err, ErrInvalidToken) {
				t.Errorf("Parse() err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

// tamper swaps the payload for one claiming the admin role, keeping the original signature.
func tamper(token string) string {
	parts := strings.Split(token, ".")
	parts[1] = "eyJyb2xlIjoiYWRtaW4iLCJpc3MiOiJlZHVjYXRvci1jb3JlIiwic3ViIjoidXNlci0xIiwiZXhwIjo0MTAyNDQ0ODAwfQ"
	return strings.Join(parts, ".")
}

func TestCacheSeconds(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	exp := func(d time.Duration) *Claims {
		return &Claims{RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(d))}}
	}
	tests := []struct {
		name   string
		claims *Claims
		want   int
	}{
		{name: "long-lived token: the cap", claims: exp(15 * time.Minute), want: 60},
		{name: "expires sooner: until expiry", claims: exp(42 * time.Second), want: 42},
		{name: "partial second rounds down", claims: exp(1500 * time.Millisecond), want: 1},
		{name: "under a second: not cached", claims: exp(500 * time.Millisecond), want: 0},
		{name: "already expired", claims: exp(-time.Second), want: 0},
		{name: "no expiry claim: not cached", claims: &Claims{}, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cacheSeconds(tt.claims, now); got != tt.want {
				t.Errorf("cacheSeconds = %d, want %d", got, tt.want)
			}
		})
	}
}
