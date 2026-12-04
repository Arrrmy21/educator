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

var (
	// ErrEmailTaken means another user already has this email (case-insensitive).
	ErrEmailTaken = errors.New("email already registered")
	// ErrNotFound means no user matches the lookup.
	ErrNotFound = errors.New("user not found")
)
