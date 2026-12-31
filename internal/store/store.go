package store

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sqids/sqids-go"
)

type Store struct {
	pool    *pgxpool.Pool
	encoder *sqids.Sqids
	cache   *redis.Client
}

var ErrNotFound = errors.New("link not found")

const dbTimeout = 2 * time.Second

func New(pool *pgxpool.Pool, encoder *sqids.Sqids, cache *redis.Client) *Store {
	return &Store{
		pool:    pool,
		encoder: encoder,
		cache:   cache,
	}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *Store) CreateLink(ctx context.Context, longURL string) (string, error) {
	var id uint64
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()

	err := s.pool.QueryRow(ctx, "SELECT nextval('link_count')").Scan(&id)
	if err != nil {
		return "", fmt.Errorf("counter row query failed: %w", err)
	}

	code, err := s.encoder.Encode([]uint64{id})
	if err != nil {
		return "", fmt.Errorf("encode short code failed: %w", err)
	}

	_, err = s.pool.Exec(ctx, "INSERT INTO links (short_code, long_url) VALUES ($1, $2)", code, longURL)
	if err != nil {
		return "", fmt.Errorf("link db write failed: %w", err)
	}

	return code, nil
}

func (s *Store) GetLongURL(ctx context.Context, code string) (string, error) {
	var longURL string
	var expiresAt *time.Time

	key := "link:" + code

	longURL, rerr := s.cache.Get(ctx, key).Result()
	if rerr == nil {
		return longURL, nil
	}
	if !errors.Is(rerr, redis.Nil) {
		log.Println("cache read failed:", rerr)
	}

	dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	err := s.pool.QueryRow(dbCtx, "SELECT long_url, expires_at FROM links WHERE short_code = $1 AND (expires_at IS NULL OR expires_at > now())", code).Scan(&longURL, &expiresAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}

	if err != nil {
		return "", fmt.Errorf("fetch long_url failed: %w", err)
	}

	if errors.Is(rerr, redis.Nil) {
		ttl := 10 * time.Minute
		if expiresAt != nil {
			ttl = min(ttl, time.Until(*expiresAt))
		}
		rerr = s.cache.Set(ctx, key, longURL, ttl).Err()
		if rerr != nil {
			log.Println("cache write failed:", rerr)
		}
	}

	return longURL, nil
}
