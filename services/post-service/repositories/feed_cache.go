package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/meloop/post-service/models"
	"github.com/redis/go-redis/v9"
)

// FeedCache abstrae el almacenamiento en caché (Redis) para el feed personalizado y preferencias.
type FeedCache interface {
	GetFeedPage(ctx context.Context, userID, mode string, page, limit int) ([]models.FeedPost, bool)
	SetFeedPage(ctx context.Context, userID, mode string, page, limit int, posts []models.FeedPost)
	GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, bool)
	SetUserMusicPreferences(ctx context.Context, userID string, prefs models.UserMusicPreferences)
	InvalidateUserFeed(ctx context.Context, userID string)
}

// RedisFeedCache implementa FeedCache sobre Redis con degradación transparente ante fallos.
type RedisFeedCache struct {
	client    *redis.Client
	feedTTL   time.Duration
	prefsTTL  time.Duration
	opTimeout time.Duration
}

// NewRedisFeedCache inicializa el cliente de caché Redis. Si redisURL está vacío, opera en modo no-op.
func NewRedisFeedCache(redisURL, password string, feedTTL, prefsTTL time.Duration) *RedisFeedCache {
	if feedTTL <= 0 {
		feedTTL = 60 * time.Second
	}
	if prefsTTL <= 0 {
		prefsTTL = 5 * time.Minute
	}

	cache := &RedisFeedCache{
		feedTTL:   feedTTL,
		prefsTTL:  prefsTTL,
		opTimeout: 150 * time.Millisecond,
	}

	trimmed := strings.TrimSpace(redisURL)
	if trimmed == "" {
		return cache
	}

	opts, err := redis.ParseURL(trimmed)
	if err != nil {
		opts = &redis.Options{
			Addr: trimmed,
		}
	}
	if password != "" {
		opts.Password = password
	}
	opts.DialTimeout = 500 * time.Millisecond
	opts.ReadTimeout = 200 * time.Millisecond
	opts.WriteTimeout = 200 * time.Millisecond

	cache.client = redis.NewClient(opts)
	return cache
}

// NewRedisFeedCacheWithClient permite inyectar un *redis.Client ya configurado.
func NewRedisFeedCacheWithClient(client *redis.Client, feedTTL, prefsTTL time.Duration) *RedisFeedCache {
	if feedTTL <= 0 {
		feedTTL = 60 * time.Second
	}
	if prefsTTL <= 0 {
		prefsTTL = 5 * time.Minute
	}
	return &RedisFeedCache{
		client:    client,
		feedTTL:   feedTTL,
		prefsTTL:  prefsTTL,
		opTimeout: 150 * time.Millisecond,
	}
}

func (c *RedisFeedCache) Ping(ctx context.Context) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("redis client not configured")
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()
	return c.client.Ping(opCtx).Err()
}

func (c *RedisFeedCache) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}

func feedPageKey(userID, mode string, page, limit int) string {
	return fmt.Sprintf("feed:list:%s:%s:p%d:l%d", userID, mode, page, limit)
}

func userPrefsKey(userID string) string {
	return fmt.Sprintf("feed:prefs:%s", userID)
}

func (c *RedisFeedCache) GetFeedPage(ctx context.Context, userID, mode string, page, limit int) ([]models.FeedPost, bool) {
	if c == nil || c.client == nil {
		return nil, false
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()

	raw, err := c.client.Get(opCtx, feedPageKey(userID, mode, page, limit)).Bytes()
	if err != nil {
		return nil, false
	}

	var posts []models.FeedPost
	if err := json.Unmarshal(raw, &posts); err != nil {
		return nil, false
	}
	return posts, true
}

func (c *RedisFeedCache) SetFeedPage(ctx context.Context, userID, mode string, page, limit int, posts []models.FeedPost) {
	if c == nil || c.client == nil {
		return
	}
	payload, err := json.Marshal(posts)
	if err != nil {
		return
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()
	_ = c.client.Set(opCtx, feedPageKey(userID, mode, page, limit), payload, c.feedTTL).Err()
}

func (c *RedisFeedCache) GetUserMusicPreferences(ctx context.Context, userID string) (models.UserMusicPreferences, bool) {
	if c == nil || c.client == nil {
		return models.UserMusicPreferences{}, false
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()

	raw, err := c.client.Get(opCtx, userPrefsKey(userID)).Bytes()
	if err != nil {
		return models.UserMusicPreferences{}, false
	}

	var prefs models.UserMusicPreferences
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return models.UserMusicPreferences{}, false
	}
	return prefs, true
}

func (c *RedisFeedCache) SetUserMusicPreferences(ctx context.Context, userID string, prefs models.UserMusicPreferences) {
	if c == nil || c.client == nil {
		return
	}
	payload, err := json.Marshal(prefs)
	if err != nil {
		return
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()
	_ = c.client.Set(opCtx, userPrefsKey(userID), payload, c.prefsTTL).Err()
}

func (c *RedisFeedCache) InvalidateUserFeed(ctx context.Context, userID string) {
	if c == nil || c.client == nil || userID == "" {
		return
	}
	opCtx, cancel := context.WithTimeout(ctx, c.opTimeout)
	defer cancel()

	pattern := fmt.Sprintf("feed:list:%s:*", userID)
	var cursor uint64
	for {
		keys, nextCursor, err := c.client.Scan(opCtx, cursor, pattern, 50).Result()
		if err != nil {
			return
		}
		if len(keys) > 0 {
			_ = c.client.Del(opCtx, keys...).Err()
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}
}
