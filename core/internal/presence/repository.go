package presence

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// onlineKey is a sorted set: member = user ID, score = last seen in Unix milliseconds.
const onlineKey = "presence:students"

// RedisStore keeps last-seen times in one Redis sorted set, shared by all Core replicas.
type RedisStore struct {
	rdb    *redis.Client
	window time.Duration
}

// NewRedisStore returns a store backed by rdb. The set expires window after the
// last write, so it does not linger once nobody is active.
func NewRedisStore(rdb *redis.Client, window time.Duration) *RedisStore {
	return &RedisStore{rdb: rdb, window: window}
}

// Touch sets userID's last-seen time.
func (s *RedisStore) Touch(ctx context.Context, userID string, at time.Time) error {
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.ZAdd(ctx, onlineKey, redis.Z{Score: float64(at.UnixMilli()), Member: userID})
		p.Expire(ctx, onlineKey, s.window)
		return nil
	})
	if err != nil {
		return fmt.Errorf("%w: touch: %w", ErrUnavailable, err)
	}
	return nil
}

// Count removes users last seen before since and returns how many are left.
func (s *RedisStore) Count(ctx context.Context, since time.Time) (int, error) {
	var card *redis.IntCmd
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.ZRemRangeByScore(ctx, onlineKey, "-inf", "("+strconv.FormatInt(since.UnixMilli(), 10))
		card = p.ZCard(ctx, onlineKey)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("%w: count: %w", ErrUnavailable, err)
	}
	return int(card.Val()), nil
}
