package auth

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"educator/core/internal/user"
)

// MemStore is an in-memory UserStore for tests. It is exported so the external
// handler tests (package auth_test) can use it too.
type MemStore struct {
	mu     sync.Mutex
	users  map[string]user.User // keyed by lowercased email, like the DB index
	nextID int
	// Err, when set, is returned by every call to simulate a storage failure.
	Err error
}

func NewMemStore() *MemStore {
	return &MemStore{users: map[string]user.User{}}
}

func (m *MemStore) Create(_ context.Context, email, passwordHash string, role user.Role) (user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return user.User{}, m.Err
	}
	key := strings.ToLower(email)
	if _, ok := m.users[key]; ok {
		return user.User{}, user.ErrEmailTaken
	}
	m.nextID++
	u := user.User{
		ID:           fmt.Sprintf("00000000-0000-0000-0000-%012d", m.nextID),
		Email:        email,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
	}
	m.users[key] = u
	return u, nil
}

func (m *MemStore) GetByEmail(_ context.Context, email string) (user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return user.User{}, m.Err
	}
	u, ok := m.users[strings.ToLower(email)]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}
