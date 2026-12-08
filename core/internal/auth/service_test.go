package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/user"
	"educator/pkg/validation"
)

func newTestService(t *testing.T, store UserStore) *Service {
	t.Helper()
	return newTestServiceWith(t, store, NewMemRefreshStore())
}

func newTestServiceWith(t *testing.T, store UserStore, refresh RefreshStore) *Service {
	t.Helper()
	svc, err := NewService(store, NewTokenIssuer(testSecret, 15*time.Minute), refresh,
		Options{RefreshTTL: 7 * 24 * time.Hour, BcryptCost: bcrypt.MinCost},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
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
				var ve *validation.Error
				if !errors.As(err, &ve) {
					t.Fatalf("err = %v, want validation.Error", err)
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

			sess, err := svc.Login(ctx, tt.email, tt.password)
			switch {
			case tt.wantFields != nil:
				var ve *validation.Error
				if !errors.As(err, &ve) || !maps.Equal(ve.Fields, tt.wantFields) {
					t.Fatalf("err = %v, want validation.Error %v", err, tt.wantFields)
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

			claims, err := svc.tokens.Parse(sess.Access.Token)
			if err != nil {
				t.Fatalf("issued token does not parse: %v", err)
			}
			if claims.Subject != registered.ID || claims.Role != user.RoleStudent {
				t.Errorf("claims = sub %q role %q, want %q student", claims.Subject, claims.Role, registered.ID)
			}
			if sess.RefreshToken == "" || sess.RefreshTTL != 7*24*time.Hour {
				t.Errorf("refresh token = %q, ttl = %v; want a token valid for 7 days", sess.RefreshToken, sess.RefreshTTL)
			}
		})
	}
}

type refreshFixture struct {
	svc     *Service
	users   *MemStore
	refresh *MemRefreshStore
	login   Session
	userID  string
}

func newRefreshFixture(t *testing.T) refreshFixture {
	t.Helper()
	users, refresh := NewMemStore(), NewMemRefreshStore()
	svc := newTestServiceWith(t, users, refresh)
	ctx := context.Background()
	u, err := svc.Register(ctx, "alice@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := svc.Login(ctx, "alice@example.com", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	return refreshFixture{svc: svc, users: users, refresh: refresh, login: sess, userID: u.ID}
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()

	t.Run("rotates and is single-use", func(t *testing.T) {
		f := newRefreshFixture(t)
		next, err := f.svc.Refresh(ctx, f.login.RefreshToken)
		if err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		if next.RefreshToken == "" || next.RefreshToken == f.login.RefreshToken {
			t.Errorf("refresh token not rotated: %q", next.RefreshToken)
		}
		claims, err := f.svc.tokens.Parse(next.Access.Token)
		if err != nil || claims.Subject != f.userID {
			t.Fatalf("new access token: claims %+v, err %v", claims, err)
		}
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("reusing old token: err = %v, want ErrInvalidRefreshToken", err)
		}
		if _, err := f.svc.Refresh(ctx, next.RefreshToken); err != nil {
			t.Errorf("rotated token must work once: %v", err)
		}
	})

	t.Run("picks up role changes", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.users.SetRole("alice@example.com", user.RoleAdmin)
		next, err := f.svc.Refresh(ctx, f.login.RefreshToken)
		if err != nil {
			t.Fatal(err)
		}
		if claims, _ := f.svc.tokens.Parse(next.Access.Token); claims == nil || claims.Role != user.RoleAdmin {
			t.Errorf("claims = %+v, want role admin", claims)
		}
	})

	t.Run("invalid tokens", func(t *testing.T) {
		f := newRefreshFixture(t)
		for _, tok := range []string{"", "unknown-token"} {
			if _, err := f.svc.Refresh(ctx, tok); !errors.Is(err, ErrInvalidRefreshToken) {
				t.Errorf("Refresh(%q) err = %v, want ErrInvalidRefreshToken", tok, err)
			}
		}
	})

	t.Run("deleted user", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.users.Delete("alice@example.com")
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("err = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("user lookup failure keeps the old token valid", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.users.GetByIDErr = errors.New("pool timeout")
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); err == nil {
			t.Fatal("want error when the user lookup fails")
		}
		f.users.GetByIDErr = nil
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); err != nil {
			t.Errorf("old token must survive a failed refresh: %v", err)
		}
	})

	t.Run("save failure returns unavailable and keeps the old token valid", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.refresh.FailSave = true
		sess, err := f.svc.Refresh(ctx, f.login.RefreshToken)
		if !errors.Is(err, ErrStoreUnavailable) {
			t.Fatalf("Refresh = %+v, %v; want ErrStoreUnavailable, not an access-only session", sess, err)
		}
		f.refresh.FailSave = false
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); err != nil {
			t.Errorf("old token must survive a failed refresh: %v", err)
		}
	})

	t.Run("concurrent refreshes: one wins, no orphaned tokens", func(t *testing.T) {
		f := newRefreshFixture(t)
		var wins, losses atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				_, err := f.svc.Refresh(ctx, f.login.RefreshToken)
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, ErrInvalidRefreshToken):
					losses.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			})
		}
		wg.Wait()
		if wins.Load() != 1 || losses.Load() != 9 {
			t.Errorf("wins = %d, losses = %d; want 1 and 9", wins.Load(), losses.Load())
		}
		if n := f.refresh.Len(); n != 1 {
			t.Errorf("%d tokens stored, want exactly the winner's new token", n)
		}
	})

	t.Run("store down", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.refresh.Down = true
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); !errors.Is(err, ErrStoreUnavailable) {
			t.Errorf("err = %v, want ErrStoreUnavailable", err)
		}
		f.refresh.Down = false
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); err != nil {
			t.Errorf("token must survive a store outage: %v", err)
		}
	})
}

func TestNewServiceRejectsNonPositiveRefreshTTL(t *testing.T) {
	for _, ttl := range []time.Duration{0, -time.Second} {
		_, err := NewService(NewMemStore(), NewTokenIssuer(testSecret, time.Minute), NewMemRefreshStore(),
			Options{RefreshTTL: ttl, BcryptCost: bcrypt.MinCost}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err == nil {
			t.Errorf("NewService with RefreshTTL %v: want error", ttl)
		}
	}
}

func TestLoginWithStoreDown(t *testing.T) {
	users, refresh := NewMemStore(), NewMemRefreshStore()
	svc := newTestServiceWith(t, users, refresh)
	ctx := context.Background()
	if _, err := svc.Register(ctx, "alice@example.com", "correct horse"); err != nil {
		t.Fatal(err)
	}
	refresh.Down = true

	sess, err := svc.Login(ctx, "alice@example.com", "correct horse")
	if err != nil {
		t.Fatalf("login must still work without the refresh store: %v", err)
	}
	if sess.Access.Token == "" || sess.RefreshToken != "" {
		t.Errorf("session = access %q, refresh %q; want access only", sess.Access.Token, sess.RefreshToken)
	}
}

func TestLogout(t *testing.T) {
	ctx := context.Background()

	t.Run("revokes the token", func(t *testing.T) {
		f := newRefreshFixture(t)
		if err := f.svc.Logout(ctx, f.login.RefreshToken); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.Refresh(ctx, f.login.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("refresh after logout: err = %v, want ErrInvalidRefreshToken", err)
		}
		if n := f.refresh.Len(); n != 0 {
			t.Errorf("%d tokens left in store, want 0", n)
		}
	})

	t.Run("idempotent and works without a token", func(t *testing.T) {
		f := newRefreshFixture(t)
		for _, tok := range []string{f.login.RefreshToken, f.login.RefreshToken, "", "unknown"} {
			if err := f.svc.Logout(ctx, tok); err != nil {
				t.Errorf("Logout(%q): %v", tok, err)
			}
		}
	})

	t.Run("store down still succeeds", func(t *testing.T) {
		f := newRefreshFixture(t)
		f.refresh.Down = true
		if err := f.svc.Logout(ctx, f.login.RefreshToken); err != nil {
			t.Errorf("err = %v, want nil", err)
		}
	})
}

type recordedActivity struct{ ids []string }

func (r *recordedActivity) Seen(userID string) { r.ids = append(r.ids, userID) }

func TestValidateAccessTokenRecordsStudents(t *testing.T) {
	tests := []struct {
		name     string
		role     user.Role
		tokenTTL time.Duration
		want     []string
	}{
		{name: "student is recorded", role: user.RoleStudent, tokenTTL: time.Minute, want: []string{"u1"}},
		{name: "admin is not", role: user.RoleAdmin, tokenTTL: time.Minute},
		{name: "invalid token is not", role: user.RoleStudent, tokenTTL: -time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			activity := &recordedActivity{}
			svc, err := NewService(NewMemStore(), NewTokenIssuer(testSecret, 15*time.Minute), NewMemRefreshStore(),
				Options{RefreshTTL: time.Hour, BcryptCost: bcrypt.MinCost, Activity: activity},
				slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			tok, err := NewTokenIssuer(testSecret, tt.tokenTTL).Issue("u1", tt.role)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = svc.ValidateAccessToken(tok.Token)
			if !slices.Equal(activity.ids, tt.want) {
				t.Errorf("recorded = %v, want %v", activity.ids, tt.want)
			}
		})
	}
}
