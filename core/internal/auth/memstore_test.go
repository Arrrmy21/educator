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
	// GetByIDErr, when set, is returned by GetByID only.
	GetByIDErr error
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

func (m *MemStore) GetByID(_ context.Context, id string) (user.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return user.User{}, m.Err
	}
	if m.GetByIDErr != nil {
		return user.User{}, m.GetByIDErr
	}
	for _, u := range m.users {
		if u.ID == id {
			return u, nil
		}
	}
	return user.User{}, user.ErrNotFound
}

// SetRole changes a stored user's role, as an admin promotion would.
func (m *MemStore) SetRole(email string, role user.Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[strings.ToLower(email)]
	u.Role = role
	m.users[strings.ToLower(email)] = u
}

// Delete removes a stored user.
func (m *MemStore) Delete(email string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.users, strings.ToLower(email))
}

// MemRefreshStore is an in-memory RefreshStore for tests. Expiry is not simulated;
// the Redis integration test covers it.
type MemRefreshStore struct {
	mu     sync.Mutex
	tokens map[string]string
	// Down, when true, makes every call fail with ErrStoreUnavailable.
	Down bool
	// FailSave, when true, makes only Save fail, to simulate a failure halfway through a refresh.
	FailSave bool
}

func NewMemRefreshStore() *MemRefreshStore {
	return &MemRefreshStore{tokens: map[string]string{}}
}

func (m *MemRefreshStore) Save(_ context.Context, tokenHash, userID string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down || m.FailSave {
		return fmt.Errorf("%w: test store down", ErrStoreUnavailable)
	}
	m.tokens[tokenHash] = userID
	return nil
}

func (m *MemRefreshStore) Peek(_ context.Context, tokenHash string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return "", fmt.Errorf("%w: test store down", ErrStoreUnavailable)
	}
	userID, ok := m.tokens[tokenHash]
	if !ok {
		return "", ErrInvalidRefreshToken
	}
	return userID, nil
}

func (m *MemRefreshStore) Consume(_ context.Context, tokenHash string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return "", fmt.Errorf("%w: test store down", ErrStoreUnavailable)
	}
	userID, ok := m.tokens[tokenHash]
	if !ok {
		return "", ErrInvalidRefreshToken
	}
	delete(m.tokens, tokenHash)
	return userID, nil
}

func (m *MemRefreshStore) Revoke(_ context.Context, tokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return fmt.Errorf("%w: test store down", ErrStoreUnavailable)
	}
	delete(m.tokens, tokenHash)
	return nil
}

// Len reports how many refresh tokens are stored.
func (m *MemRefreshStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tokens)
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
