// Package auth registers users, checks credentials and manages sessions
// (short-lived access JWTs plus single-use refresh tokens).
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/user"
	"educator/pkg/validation"
)

const (
	maxEmailLen       = 254
	minPasswordRunes  = 8
	maxPasswordBytes  = 72 // bcrypt ignores input past 72 bytes; reject instead of silently truncating
	dummyHashPassword = "timing-equalizer"
)

// ErrInvalidCredentials is returned for a wrong password and for an unknown email alike,
// so the response does not reveal which emails are registered.
var ErrInvalidCredentials = errors.New("invalid email or password")

// UserStore is the user storage the auth service needs.
type UserStore interface {
	Create(ctx context.Context, email, passwordHash string, role user.Role) (user.User, error)
	GetByEmail(ctx context.Context, email string) (user.User, error)
	GetByID(ctx context.Context, id string) (user.User, error)
}

// RefreshStore keeps refresh tokens by hash. Errors wrap ErrStoreUnavailable when the
// store is unreachable; Consume returns ErrInvalidRefreshToken for unknown tokens.
type RefreshStore interface {
	Save(ctx context.Context, tokenHash, userID string, ttl time.Duration) error
	Peek(ctx context.Context, tokenHash string) (string, error)
	Consume(ctx context.Context, tokenHash string) (string, error)
	Revoke(ctx context.Context, tokenHash string) error
}

// ActivityRecorder is told about each student whose access token was accepted.
// Seen must not block: it runs on every authenticated request.
type ActivityRecorder interface {
	Seen(userID string)
}

// Options tunes the Service.
type Options struct {
	RefreshTTL time.Duration
	BcryptCost int
	// Activity, when set, receives students' token checks (the online counter).
	Activity ActivityRecorder
}

// Session is what a successful login or refresh hands to the client.
// RefreshToken is empty when the refresh store is unavailable: the client
// then keeps only the access token and has to log in again when it expires.
type Session struct {
	Access       AccessToken
	RefreshToken string
	RefreshTTL   time.Duration
}

// Service implements registration, login, token refresh and logout.
type Service struct {
	users     UserStore
	tokens    *TokenIssuer
	refresh   RefreshStore
	opts      Options
	dummyHash []byte
	log       *slog.Logger
}

// NewService returns a Service.
func NewService(users UserStore, tokens *TokenIssuer, refresh RefreshStore, opts Options, log *slog.Logger) (*Service, error) {
	if opts.RefreshTTL <= 0 {
		// A zero TTL would store tokens in Redis without expiry.
		return nil, errors.New("refresh token TTL must be positive")
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte(dummyHashPassword), opts.BcryptCost)
	if err != nil {
		return nil, fmt.Errorf("generate dummy hash: %w", err)
	}
	return &Service{users: users, tokens: tokens, refresh: refresh, opts: opts, dummyHash: dummy, log: log}, nil
}

// Register creates a student account. The email is stored trimmed and lowercased.
func (s *Service) Register(ctx context.Context, email, password string) (user.User, error) {
	email = normalizeEmail(email)
	if err := validateRegistration(email, password); err != nil {
		return user.User{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.opts.BcryptCost)
	if err != nil {
		return user.User{}, fmt.Errorf("hash password: %w", err)
	}
	u, err := s.users.Create(ctx, email, string(hash), user.RoleStudent)
	if err != nil {
		return user.User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// Login checks the credentials and starts a session.
func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email = normalizeEmail(email)
	fields := map[string]string{}
	if email == "" {
		fields["email"] = "is required"
	}
	if password == "" {
		fields["password"] = "is required"
	}
	if len(fields) > 0 {
		return Session{}, &validation.Error{Fields: fields}
	}
	if len(password) > maxPasswordBytes {
		// Registration never accepts such a password, so it cannot match.
		return Session{}, ErrInvalidCredentials
	}

	u, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, user.ErrNotFound) {
		// Spend the same bcrypt time as a real check so response timing does not reveal the email is unknown.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("find user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return Session{}, ErrInvalidCredentials
		}
		return Session{}, fmt.Errorf("compare password: %w", err)
	}

	return s.startSession(ctx, u)
}

// Refresh exchanges a refresh token for a new session; each refresh token works once.
//
// The old token is consumed last: until the new one is saved, any failure leaves the
// old token valid so the client can retry. The final atomic consume decides races:
// a concurrent refresh that loses it deletes its own new token and gets
// ErrInvalidRefreshToken.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Session, error) {
	if refreshToken == "" {
		return Session{}, ErrInvalidRefreshToken
	}
	oldHash := hashRefreshToken(refreshToken)
	userID, err := s.refresh.Peek(ctx, oldHash)
	if err != nil {
		return Session{}, err
	}
	// Re-read the user so role changes apply on the next refresh.
	u, err := s.users.GetByID(ctx, userID)
	if errors.Is(err, user.ErrNotFound) {
		return Session{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return Session{}, fmt.Errorf("find user: %w", err)
	}

	access, err := s.tokens.Issue(u.ID, u.Role)
	if err != nil {
		return Session{}, err
	}
	token, newHash, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	// A client that disconnects now must not leave the rotation half done.
	wctx := context.WithoutCancel(ctx)
	if err := s.refresh.Save(wctx, newHash, u.ID, s.opts.RefreshTTL); err != nil {
		return Session{}, err
	}
	if _, err := s.refresh.Consume(wctx, oldHash); err != nil {
		if rerr := s.refresh.Revoke(wctx, newHash); rerr != nil {
			s.log.WarnContext(ctx, "refresh: could not drop unused new token", "user_id", u.ID, "error", rerr)
		}
		return Session{}, err
	}
	return Session{Access: access, RefreshToken: token, RefreshTTL: s.opts.RefreshTTL}, nil
}

// ValidateAccessToken verifies an access token and returns its claims. It does not
// hit the database: a token stays valid until it expires (at most the access TTL),
// even if the user is deleted or their role changes meanwhile. A valid student
// token counts as activity for the online counter.
func (s *Service) ValidateAccessToken(raw string) (*Claims, error) {
	claims, err := s.tokens.Parse(raw)
	if err != nil {
		return nil, err
	}
	if s.opts.Activity != nil && claims.Role == user.RoleStudent {
		s.opts.Activity.Seen(claims.Subject)
	}
	return claims, nil
}

// Logout revokes the refresh token. It succeeds without a token and, when the store
// is down, logs and succeeds anyway: the client still drops its cookie.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	err := s.refresh.Revoke(ctx, hashRefreshToken(refreshToken))
	if errors.Is(err, ErrStoreUnavailable) {
		s.log.WarnContext(ctx, "logout: refresh token not revoked, store unavailable", "error", err)
		return nil
	}
	return err
}

// startSession issues a login session. Without the refresh store it degrades to an
// access-only session rather than failing the login.
func (s *Service) startSession(ctx context.Context, u user.User) (Session, error) {
	access, err := s.tokens.Issue(u.ID, u.Role)
	if err != nil {
		return Session{}, err
	}
	token, hash, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	err = s.refresh.Save(ctx, hash, u.ID, s.opts.RefreshTTL)
	if errors.Is(err, ErrStoreUnavailable) {
		s.log.WarnContext(ctx, "session without refresh token, store unavailable", "user_id", u.ID, "error", err)
		return Session{Access: access}, nil
	}
	if err != nil {
		return Session{}, err
	}
	return Session{Access: access, RefreshToken: token, RefreshTTL: s.opts.RefreshTTL}, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateRegistration(email, password string) error {
	fields := map[string]string{}

	switch {
	case email == "":
		fields["email"] = "is required"
	case len(email) > maxEmailLen: // RFC 5321 limits addresses in octets, not characters
		fields["email"] = fmt.Sprintf("must be at most %d bytes", maxEmailLen)
	default:
		// ParseAddress also accepts `Name <a@b.c>`; require a bare address.
		if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
			fields["email"] = "must be a valid email address"
		}
	}

	switch {
	case password == "":
		fields["password"] = "is required"
	case utf8.RuneCountInString(password) < minPasswordRunes:
		fields["password"] = fmt.Sprintf("must be at least %d characters", minPasswordRunes)
	case len(password) > maxPasswordBytes:
		fields["password"] = fmt.Sprintf("must be at most %d bytes", maxPasswordBytes)
	}

	if len(fields) > 0 {
		return &validation.Error{Fields: fields}
	}
	return nil
}
