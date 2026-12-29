package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sqids/sqids-go"
)

type createLinkRequest struct {
	URL string `json:"url"`
}

func Health(pool *pgxpool.Pool) http.HandlerFunc {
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

func CreateLink(pool *pgxpool.Pool, encoder *sqids.Sqids) http.HandlerFunc {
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

func Redirect(pool *pgxpool.Pool) http.HandlerFunc {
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
