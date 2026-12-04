package auth

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/user"
)

func newTestService(t *testing.T, store UserStore) *Service {
	t.Helper()
	svc, err := NewService(store, NewTokenIssuer(testSecret, 15*time.Minute), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name       string
		email      string
		password   string
		wantEmail  string
		wantFields map[string]string
	}{
		{name: "valid", email: "alice@example.com", password: "correct horse", wantEmail: "alice@example.com"},
		{name: "email normalized", email: "  Alice@Example.COM ", password: "correct horse", wantEmail: "alice@example.com"},
		{name: "8 multibyte runes accepted", email: "a@example.com", password: "пароль12", wantEmail: "a@example.com"},
		{name: "72-byte password accepted", email: "a@example.com", password: strings.Repeat("x", 72), wantEmail: "a@example.com"},
		{name: "missing both", wantFields: map[string]string{"email": "is required", "password": "is required"}},
		{name: "blank email", email: "   ", password: "correct horse", wantFields: map[string]string{"email": "is required"}},
		{name: "invalid email", email: "not-an-email", password: "correct horse", wantFields: map[string]string{"email": "must be a valid email address"}},
		{name: "display-name email", email: "Alice <alice@example.com>", password: "correct horse", wantFields: map[string]string{"email": "must be a valid email address"}},
		{name: "email too long", email: strings.Repeat("a", 250) + "@x.io", password: "correct horse", wantFields: map[string]string{"email": "must be at most 254 bytes"}},
		{name: "short password", email: "a@example.com", password: "short", wantFields: map[string]string{"password": "must be at least 8 characters"}},
		{name: "password over 72 bytes", email: "a@example.com", password: strings.Repeat("x", 73), wantFields: map[string]string{"password": "must be at most 72 bytes"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMemStore()
			u, err := newTestService(t, store).Register(context.Background(), tt.email, tt.password)

			if tt.wantFields != nil {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("err = %v, want ValidationError", err)
				}
				if !maps.Equal(ve.Fields, tt.wantFields) {
					t.Errorf("fields = %v, want %v", ve.Fields, tt.wantFields)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if u.Email != tt.wantEmail || u.Role != user.RoleStudent {
				t.Errorf("user = %+v, want email %q, role student", u, tt.wantEmail)
			}
			if u.PasswordHash == tt.password {
				t.Fatal("password stored in plain text")
			}
			if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(tt.password)); err != nil {
				t.Errorf("stored hash does not match password: %v", err)
			}
		})
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	svc := newTestService(t, NewMemStore())
	ctx := context.Background()
	if _, err := svc.Register(ctx, "alice@example.com", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, "ALICE@example.com", "another pass"); !errors.Is(err, user.ErrEmailTaken) {
		t.Errorf("err = %v, want ErrEmailTaken", err)
	}
}

func TestLogin(t *testing.T) {
	store := NewMemStore()
	svc := newTestService(t, store)
	ctx := context.Background()
	registered, err := svc.Register(ctx, "alice@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	// bcrypt compares only the first 72 bytes, so without the login length guard
	// any suffix appended to this password would log in.
	if _, err := svc.Register(ctx, "max@example.com", strings.Repeat("x", 72)); err != nil {
		t.Fatal(err)
	}
	storeErr := errors.New("connection reset")

	tests := []struct {
		name       string
		email      string
		password   string
		storeErr   error
		wantErr    error
		wantFields map[string]string
	}{
		{name: "valid", email: "alice@example.com", password: "correct horse"},
		{name: "email in other case with spaces", email: " ALICE@example.com", password: "correct horse"},
		{name: "wrong password", email: "alice@example.com", password: "wrong horse", wantErr: ErrInvalidCredentials},
		{name: "unknown email", email: "bob@example.com", password: "correct horse", wantErr: ErrInvalidCredentials},
		{name: "72-byte password plus suffix rejected", email: "max@example.com", password: strings.Repeat("x", 73), wantErr: ErrInvalidCredentials},
		{name: "missing fields", wantFields: map[string]string{"email": "is required", "password": "is required"}},
		{name: "storage failure is not hidden as 401", email: "alice@example.com", password: "correct horse", storeErr: storeErr, wantErr: storeErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store.Err = tt.storeErr
			defer func() { store.Err = nil }()

			tok, err := svc.Login(ctx, tt.email, tt.password)
			switch {
			case tt.wantFields != nil:
				var ve *ValidationError
				if !errors.As(err, &ve) || !maps.Equal(ve.Fields, tt.wantFields) {
					t.Fatalf("err = %v, want ValidationError %v", err, tt.wantFields)
				}
				return
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			case err != nil:
				t.Fatalf("unexpected error: %v", err)
			}

			claims, err := svc.tokens.Parse(tok.Token)
			if err != nil {
				t.Fatalf("issued token does not parse: %v", err)
			}
			if claims.Subject != registered.ID || claims.Role != user.RoleStudent {
				t.Errorf("claims = sub %q role %q, want %q student", claims.Subject, claims.Role, registered.ID)
			}
		})
	}
}
