package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

func preferenceCacheKeys(id string) (string, string) {
	hash := sha256.Sum256([]byte(id))
	key := "music:preferences:v1:" + hex.EncodeToString(hash[:])
	return key, key + ":version"
}

func (c *RedisSearchCache) GetBatch(ctx context.Context, ids []string) (map[string]UserPreferences, map[string]string, error) {
	keys := make([]string, 0, len(ids)*2)
	for _, id := range ids {
		valueKey, versionKey := preferenceCacheKeys(id)
		keys = append(keys, valueKey, versionKey)
	}
	values, err := c.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, nil, fmt.Errorf("read preference cache: %w", err)
	}
	result := make(map[string]UserPreferences, len(ids))
	versions := make(map[string]string, len(ids))
	for i, id := range ids {
		if version, ok := values[2*i+1].(string); ok {
			versions[id] = version
		}
		if values[2*i] == nil {
			continue
		}
		raw, ok := values[2*i].(string)
		if !ok {
			return nil, nil, fmt.Errorf("invalid preference cache value")
		}
		var data UserPreferences
		if err := json.Unmarshal([]byte(raw), &data); err != nil || data.Songs == nil || data.Artists == nil || data.Genres == nil {
			return nil, nil, fmt.Errorf("invalid preference cache data")
		}
		result[id] = data
	}
	return result, versions, nil
}

func (c *RedisSearchCache) SetIfUnchanged(ctx context.Context, id, version string, data UserPreferences) error {
	value, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encode preference cache: %w", err)
	}
	key, versionKey := preferenceCacheKeys(id)
	const script = `
if (redis.call("GET", KEYS[2]) or "") == ARGV[1] then
    redis.call("SET", KEYS[1], ARGV[2], "PX", ARGV[3])
end
return 1`
	return c.client.Eval(ctx, script, []string{key, versionKey}, version, value, (5 * time.Minute).Milliseconds()).Err()
}

func (c *RedisSearchCache) InvalidatePreferences(ctx context.Context, id string) error {
	key, versionKey := preferenceCacheKeys(id)
	const script = `
redis.call("INCR", KEYS[2])
redis.call("PEXPIRE", KEYS[2], ARGV[1])
redis.call("DEL", KEYS[1])
return 1`
	return c.client.Eval(ctx, script, []string{key, versionKey}, (10 * time.Minute).Milliseconds()).Err()
}
