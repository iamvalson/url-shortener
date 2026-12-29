package ratelimit

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var tokenBucket = redis.NewScript(`
local capacity = tonumber(ARGV[1])
local refill_ms = tonumber(ARGV[2])
local now = tonumber(ARGV[3])

local data = redis.call("HMGET", KEYS[1], "tokens", "last_seen")
local tokens = tonumber(data[1]) or capacity
local last_seen = tonumber(data[2]) or now

tokens = math.min(capacity, tokens + math.max(0, now - last_seen) / refill_ms)

local allowed = 0
if tokens >= 1 then
	tokens = tokens - 1
	allowed  = 1
end

redis.call("HSET", KEYS[1], "tokens", tokens, "last_seen", now)
redis.call("PEXPIRE", KEYS[1], capacity * refill_ms)
return allowed
`)

type Limiter struct {
	cache    *redis.Client
	capacity int
	refill   time.Duration
}

func New(cache *redis.Client, capacity int, refill time.Duration) *Limiter {
	return &Limiter{
		cache:    cache,
		capacity: capacity,
		refill:   refill,
	}
}

func (l *Limiter) Allow(ctx context.Context, key string) (bool, error) {
	result, err := tokenBucket.Run(ctx, l.cache, []string{"rate:" + key}, l.capacity, l.refill.Milliseconds(), time.Now().UnixMilli()).Int()
	if err != nil {
		return false, err
	}
	return result == 1, nil
}
