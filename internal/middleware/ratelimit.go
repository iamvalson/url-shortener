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

			logger.Info("ip debug",
	"remote_addr", r.RemoteAddr,
	"xff", r.Header.Values("X-Forwarded-For"),
	"true_client_ip", r.Header.Get("True-Client-IP"),
	"cf_connecting_ip", r.Header.Get("CF-Connecting-IP"),
)

			clientIP, _, err := net.SplitHostPort(r.RemoteAddr)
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
