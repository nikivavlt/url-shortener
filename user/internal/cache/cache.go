package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Cache provides Redis-based session caching operations.
type Cache struct {
	client *redis.Client
}

// New creates a new Cache using the provided Redis client.
func New(client *redis.Client) *Cache {
	return &Cache{client: client}
}

func sessionKey(sid string) string {
	return "session:" + sid
}

// SetSession stores a user ID associated with a session ID and expiration time.
func (r *Cache) SetSession(ctx context.Context, sid, userID string, ttl time.Duration) error {
	if err := r.client.Set(ctx, sessionKey(sid), userID, ttl).Err(); err != nil {
		return fmt.Errorf("cache set session: %w", err)
	}
	return nil
}

// GetSession retrieves the user ID associated with a session ID.
// It returns an empty string if the session is not present in the cache.
func (r *Cache) GetSession(ctx context.Context, sid string) (string, error) {
	userID, err := r.client.Get(ctx, sessionKey(sid)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("cache get session: %w", err)
	}
	return userID, nil
}

// DelSession removes a session from the Redis cache.
func (r *Cache) DelSession(ctx context.Context, sid string) error {
	if err := r.client.Del(ctx, sessionKey(sid)).Err(); err != nil {
		return fmt.Errorf("cache del session: %w", err)
	}
	return nil
}
