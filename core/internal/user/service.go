package user

import (
	"context"
	"fmt"
)

// Store is the user storage the service needs.
type Store interface {
	GetByID(ctx context.Context, id string) (User, error)
}

// Service implements user profile operations.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Get returns the user with the given ID, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (User, error) {
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}
