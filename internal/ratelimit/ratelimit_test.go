package ratelimit

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestAllowBlocksWhenBucketIsEmpty(t *testing.T) {
	ctx := context.Background()
	cache := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer cache.Close()

	// 3 tokens, and refilling is too slow to matter during the test
	limiter := New(cache, 3, time.Hour)
	// a new key each run, so an earlier run can't affect this one
	key := fmt.Sprintf("test:%d", time.Now().UnixNano())

	for i := 1; i <= 3; i++ {
		allowed, err := limiter.Allow(ctx, key)
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if !allowed {
			t.Fatalf("request %d: blocked, want allowed", i)
		}
	}

	allowed, err := limiter.Allow(ctx, key)
	if err != nil {
		t.Fatalf("request 4: %v", err)
	}
	if allowed {
		t.Fatal("request 4: allowed, want blocked")
	}
}

func TestAllowRefills(t *testing.T) {
	ctx := context.Background()
	cache := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer cache.Close()

	// 1 token, earned back every 200ms
	limiter := New(cache, 1, 200*time.Millisecond)
	key := fmt.Sprintf("test:%d", time.Now().UnixNano())

	// check makes one request and compares the answer with what we expect
	check := func(step string, want bool) {
		t.Helper()
		allowed, err := limiter.Allow(ctx, key)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if allowed != want {
			t.Fatalf("%s: allowed = %v, want %v", step, allowed, want)
		}
	}

	check("first request", true)
	check("straight after", false)
	time.Sleep(300 * time.Millisecond)
	check("after waiting", true)
}
