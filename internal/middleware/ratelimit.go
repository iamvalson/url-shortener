package middleware

import (
	"log/slog"
	"net"
	"net/http"

	"github.com/iamvalson/url-shortener/internal/ratelimit"
)

func RateLimiter(limiter *ratelimit.Limiter, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

			clientIP, err := clientIP(r)
			if err != nil {
				logger.Warn("failed to get clientIP", "error", err)
				next.ServeHTTP(w, r)
				return
			}
			allowed, err := limiter.Allow(r.Context(), clientIP)
			if err != nil {
				logger.Warn("failed to apply rate limiting", "error", err)
				next.ServeHTTP(w, r)
				return
			}
			if !allowed {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)

		})
	}
}


func clientIP(r *http.Request) (string, error) {
	if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
		return ip, nil
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return host, err
}
