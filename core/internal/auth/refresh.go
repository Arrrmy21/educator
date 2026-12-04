package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	// ErrInvalidRefreshToken covers missing, unknown, expired and already-used refresh tokens.
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
	// ErrStoreUnavailable means the refresh-token store (Redis) cannot be reached.
	ErrStoreUnavailable = errors.New("refresh token store unavailable")
)

const refreshKeyPrefix = "refresh:"

// RedisRefreshStore keeps refresh tokens in Redis, keyed by the token's SHA-256 hash
// so a Redis dump holds no usable tokens. Redis expiry enforces the token lifetime.
type RedisRefreshStore struct {
	rdb *redis.Client
}

// NewRedisRefreshStore returns a store backed by rdb.
func NewRedisRefreshStore(rdb *redis.Client) *RedisRefreshStore {
	return &RedisRefreshStore{rdb: rdb}
}

// Save stores the token hash for userID until ttl passes.
func (s *RedisRefreshStore) Save(ctx context.Context, tokenHash, userID string, ttl time.Duration) error {
	if err := s.rdb.Set(ctx, refreshKeyPrefix+tokenHash, userID, ttl).Err(); err != nil {
		return fmt.Errorf("%w: save: %w", ErrStoreUnavailable, err)
	}
	return nil
}

// Peek returns the owner of the token without consuming it.
func (s *RedisRefreshStore) Peek(ctx context.Context, tokenHash string) (string, error) {
	userID, err := s.rdb.Get(ctx, refreshKeyPrefix+tokenHash).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrInvalidRefreshToken
	}
	if err != nil {
		return "", fmt.Errorf("%w: peek: %w", ErrStoreUnavailable, err)
	}
	return userID, nil
}

// Consume returns the owner of the token and deletes it in one atomic step (GETDEL),
// so of two concurrent refreshes with the same token exactly one succeeds.
func (s *RedisRefreshStore) Consume(ctx context.Context, tokenHash string) (string, error) {
	userID, err := s.rdb.GetDel(ctx, refreshKeyPrefix+tokenHash).Result()
	if errors.Is(err, redis.Nil) {
		return "", ErrInvalidRefreshToken
	}
	if err != nil {
		return "", fmt.Errorf("%w: consume: %w", ErrStoreUnavailable, err)
	}
	return userID, nil
}

// Revoke deletes the token; revoking an unknown token is not an error.
func (s *RedisRefreshStore) Revoke(ctx context.Context, tokenHash string) error {
	if err := s.rdb.Del(ctx, refreshKeyPrefix+tokenHash).Err(); err != nil {
		return fmt.Errorf("%w: revoke: %w", ErrStoreUnavailable, err)
	}
	return nil
}

// newRefreshToken returns a random opaque token for the client and the hash to store.
func newRefreshToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate refresh token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashRefreshToken(token), nil
}

func hashRefreshToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
