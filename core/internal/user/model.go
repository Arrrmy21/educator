// Package user owns user accounts and their storage.
package user

import (
	"errors"
	"time"
)

// Role controls what a user may do; services check it via the X-User-Role header.
type Role string

const (
	RoleStudent Role = "student"
	RoleAdmin   Role = "admin"
)

// User is a registered account.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
}

// View is the public JSON form of a user; it never includes the password hash.
type View struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// NewView returns the public form of u.
func NewView(u User) View {
	return View{ID: u.ID, Email: u.Email, Role: u.Role, CreatedAt: u.CreatedAt}
}

var (
	// ErrEmailTaken means another user already has this email (case-insensitive).
	ErrEmailTaken = errors.New("email already registered")
	// ErrNotFound means no user matches the lookup.
	ErrNotFound = errors.New("user not found")
)
