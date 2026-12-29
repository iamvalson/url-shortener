package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sqids/sqids-go"
)

type Store struct {
	pool    *pgxpool.Pool
	encoder *sqids.Sqids
}

var ErrNotFound = errors.New("link not found")

func New(pool *pgxpool.Pool, encoder *sqids.Sqids) *Store {
	return &Store{
		pool:    pool,
		encoder: encoder,
	}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *Store) CreateLink(ctx context.Context, longURL string) (string, error) {
	var id uint64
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
	err := s.pool.QueryRow(ctx, "SELECT long_url FROM links WHERE short_code = $1 AND (expires_at IS NULL OR expires_at > now())", code).Scan(&longURL)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}

	if err != nil {
		return "", fmt.Errorf("fetch long_url failed: %w", err)
	}

	return longURL, nil
}
