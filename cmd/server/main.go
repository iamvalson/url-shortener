package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/sqids/sqids-go"
)

type createLinkRequest struct {
	URL string `json:"url"`
}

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
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dbCancel()

	pool, err := pgxpool.New(dbCtx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("bad database settings: ", err)
	}
	defer pool.Close()

	if err := pool.Ping(dbCtx); err != nil {
		log.Fatal("cannot reach database: ", err)
	}
	logger.Info("connected to database")

	// Sqids Encoder
	alphabet := os.Getenv("SQIDS_ALPHABET")
	if alphabet == "" {
		log.Fatal("SQIDS_ALPHABET is not set")
	}

	encoder, err := sqids.New(sqids.Options{MinLength: 6, Alphabet: alphabet})

	if err != nil {
		log.Fatal("failed to create encoder: ", err)
	}

	// Routes
	r := chi.NewRouter()
	r.Use(requestLogger(logger))
	r.Get("/health", health(pool))
	r.Post("/links", createLink(pool, encoder))
	r.Get("/{code}", redirect(pool))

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

func health(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("API has unhealthy service(s)"))
			return
		}

		w.WriteHeader(http.StatusOK)
		w.Write([]byte("API is healthy"))
	}
}

func createLink(pool *pgxpool.Pool, encoder *sqids.Sqids) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req createLinkRequest
		err := json.NewDecoder(r.Body).Decode(&req)

		if err != nil {
			http.Error(w, "invalid JSON body", http.StatusBadRequest)
			return
		}

		if req.URL == "" {
			http.Error(w, "url is empty", http.StatusBadRequest)
			return
		}

		if !isValidURL(req.URL) {
			http.Error(w, "invalid url", http.StatusBadRequest)
			return
		}

		var id int64
		err = pool.QueryRow(r.Context(), "SELECT nextval('link_count')").Scan(&id)
		if err != nil {
			log.Println("counter row query failed: ", err)
			http.Error(w, "something went wrong", http.StatusInternalServerError)
			return
		}

		code, err := encoder.Encode([]uint64{uint64(id)})
		if err != nil {
			log.Println("url encoding failed: ", err)
			http.Error(w, "something went wrong", http.StatusInternalServerError)
			return
		}

		_, err = pool.Exec(r.Context(), "INSERT INTO links (short_code, long_url) VALUES ($1, $2)", code, req.URL)
		if err != nil {
			log.Println("link db write failed: ", err)
			http.Error(w, "something went wrong", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"short_code": code})
	}
}

func redirect(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := chi.URLParam(r, "code")

		var longURL string
		err := pool.QueryRow(r.Context(), "SELECT long_url FROM links WHERE short_code = $1 AND (expires_at IS NULL OR expires_at > now())", code).Scan(&longURL)

		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "link not found", http.StatusNotFound)
			return
		}

		if err != nil {
			log.Println("fetch long_url failed: ", err)
			http.Error(w, "something went wrong", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, longURL, http.StatusFound)
	}
}

func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			logger.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

func isValidURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	if u.Host == "" {
		return false
	}

	return true

}
