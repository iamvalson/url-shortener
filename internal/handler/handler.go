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
	"github.com/iamvalson/url-shortener/internal/store"
)

type createLinkRequest struct {
	URL string `json:"url"`
}

func Health(st *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := st.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("API has unhealthy service(s)"))
			return
		}

		w.WriteHeader(http.StatusOK)
		w.Write([]byte("API is healthy"))
	}
}

func CreateLink(st *store.Store) http.HandlerFunc {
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

		code, err := st.CreateLink(r.Context(), req.URL)

		if err != nil {
			log.Println(err)
			if errors.Is(err, context.DeadlineExceeded) {
				http.Error(w, "service is busy, try again", http.StatusServiceUnavailable)
				return
			}
			http.Error(w, "something went wrong", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]string{"short_code": code})
	}
}

func Redirect(st *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := chi.URLParam(r, "code")

		longURL, err := st.GetLongURL(r.Context(), code)

		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, "link not found", http.StatusNotFound)
			return
		}

		if err != nil {
			log.Println(err)
			if errors.Is(err, context.DeadlineExceeded) {
				http.Error(w, "service is busy, try again", http.StatusServiceUnavailable)
				return
			}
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
