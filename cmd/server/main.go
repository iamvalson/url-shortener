package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/iamvalson/url-shortener/internal/handler"
	"github.com/iamvalson/url-shortener/internal/middleware"
	"github.com/iamvalson/url-shortener/internal/ratelimit"
	"github.com/iamvalson/url-shortener/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"github.com/sqids/sqids-go"
)

func main() {
	err := godotenv.Load()
	if err != nil {
		log.Println("No .env file, using environment variables")
	}

	port := os.Getenv("PORT")

	if port == "" {
		port = "4000"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// Database connection
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dbCancel()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(dbCtx, dbURL)
	if err != nil {
		log.Fatal("bad database settings: ", err)
	}
	defer pool.Close()

	if err := pool.Ping(dbCtx); err != nil {
		log.Fatal("cannot reach database: ", err)
	}
	logger.Info("connected to database")

	// Redis Connection
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		log.Fatal("REDIS_URL is not set")
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatal("bad redis settings: ", err)
	}
	opts.DialTimeout = 500 * time.Millisecond
	opts.ReadTimeout = 200 * time.Millisecond
	opts.WriteTimeout = 200 * time.Millisecond
	opts.DialerRetries = 1
	opts.MaxRetries = -1

	cache := redis.NewClient(opts)
	defer cache.Close()

	err = cache.Ping(dbCtx).Err()
	if err != nil {
		logger.Warn("cannot reach redis", "error", err)
	} else {
		logger.Info("connected to redis")
	}

	// Sqids Encoder
	alphabet := os.Getenv("SQIDS_ALPHABET")
	if alphabet == "" {
		log.Fatal("SQIDS_ALPHABET is not set")
	}

	encoder, err := sqids.New(sqids.Options{MinLength: 6, Alphabet: alphabet})

	if err != nil {
		log.Fatal("failed to create encoder: ", err)
	}

	// Store and Rate Limiter
	newStore := store.New(pool, encoder, cache)
	limiter := ratelimit.New(cache, 10, 6*time.Second)

	// Metrics Token
	token := os.Getenv("METRICS_TOKEN")
	if token == "" {
		log.Fatal("METRICS_TOKEN is not set")
	}

	// Routes
	r := chi.NewRouter()
	r.Use(middleware.RequestLogger(logger))
	r.Use(middleware.Metrics)
	r.With(middleware.RequireToken(token)).Handle("/metrics", promhttp.Handler())
	r.Get("/health", handler.Health(newStore))
	r.With(middleware.RateLimiter(limiter, logger)).Post("/links", handler.CreateLink(newStore))
	r.Get("/{code}", handler.Redirect(newStore))

	s := &http.Server{
		Addr:           ":" + port,
		Handler:        r,
		ReadTimeout:    10 * time.Second,
		WriteTimeout:   10 * time.Second,
		MaxHeaderBytes: 1 << 20,
		IdleTimeout:    10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	defer stop()

	logger.Info("API running", "port", port)

	go func() {
		err := s.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := s.Shutdown(shutdownCtx); err != nil {
		log.Fatal(err)
	}
	logger.Info("server stopped")
}
