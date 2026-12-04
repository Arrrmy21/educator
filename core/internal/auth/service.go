// Package auth registers users, checks credentials and issues access tokens.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/user"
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

// ValidationError lists invalid input fields with a message for each.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed: %v", e.Fields)
}

// UserStore is the user storage the auth service needs.
type UserStore interface {
	Create(ctx context.Context, email, passwordHash string, role user.Role) (user.User, error)
	GetByEmail(ctx context.Context, email string) (user.User, error)
}

// Service implements registration and login.
type Service struct {
	users      UserStore
	tokens     *TokenIssuer
	bcryptCost int
	dummyHash  []byte
}

// NewService returns a Service hashing passwords with the given bcrypt cost.
func NewService(users UserStore, tokens *TokenIssuer, bcryptCost int) (*Service, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte(dummyHashPassword), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("generate dummy hash: %w", err)
	}
	return &Service{users: users, tokens: tokens, bcryptCost: bcryptCost, dummyHash: dummy}, nil
}

// Register creates a student account. The email is stored trimmed and lowercased.
func (s *Service) Register(ctx context.Context, email, password string) (user.User, error) {
	email = normalizeEmail(email)
	if err := validateRegistration(email, password); err != nil {
		return user.User{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return user.User{}, fmt.Errorf("hash password: %w", err)
	}
	u, err := s.users.Create(ctx, email, string(hash), user.RoleStudent)
	if err != nil {
		return user.User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// Login checks the credentials and issues an access token.
func (s *Service) Login(ctx context.Context, email, password string) (AccessToken, error) {
	email = normalizeEmail(email)
	fields := map[string]string{}
	if email == "" {
		fields["email"] = "is required"
	}
	if password == "" {
		fields["password"] = "is required"
	}
	if len(fields) > 0 {
		return AccessToken{}, &ValidationError{Fields: fields}
	}
	if len(password) > maxPasswordBytes {
		// Registration never accepts such a password, so it cannot match.
		return AccessToken{}, ErrInvalidCredentials
	}

	u, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, user.ErrNotFound) {
		// Spend the same bcrypt time as a real check so response timing does not reveal the email is unknown.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return AccessToken{}, ErrInvalidCredentials
	}
	if err != nil {
		return AccessToken{}, fmt.Errorf("find user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return AccessToken{}, ErrInvalidCredentials
		}
		return AccessToken{}, fmt.Errorf("compare password: %w", err)
	}

	return s.tokens.Issue(u.ID, u.Role)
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
		return &ValidationError{Fields: fields}
	}
	return nil
}
