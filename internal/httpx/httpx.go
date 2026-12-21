// Package httpx contains HTTP helpers shared by the public and admin handlers.
package httpx

import (
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ClientIP returns the real client IP, honouring Cloudflare / proxy headers only
// when the app is explicitly configured to trust the proxy.
func ClientIP(r *http.Request, trustedProxy bool) string {
	if trustedProxy {
		if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
			return ip
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if i := strings.IndexByte(xff, ','); i > 0 {
				return strings.TrimSpace(xff[:i])
			}
			return strings.TrimSpace(xff)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Limiter is a fixed-window in-memory rate limiter keyed by an arbitrary string.
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
}

type limitEntry struct {
	start time.Time
	count int
}

func NewLimiter() *Limiter { return &Limiter{entries: map[string]*limitEntry{}} }

// Allow reports whether key is under limit for the current window.
func (l *Limiter) Allow(key string, limit int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) >= window {
		if len(l.entries) > 20000 { // prune stale keys
			for k, v := range l.entries {
				if now.Sub(v.start) >= window {
					delete(l.entries, k)
				}
			}
		}
		l.entries[key] = &limitEntry{start: now, count: 1}
		return true
	}
	if e.count >= limit {
		return false
	}
	e.count++
	return true
}

// FailureLimiter counts failures per key and blocks after max within window.
type FailureLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
}

func NewFailureLimiter() *FailureLimiter {
	return &FailureLimiter{entries: map[string]*limitEntry{}}
}

// Allowed reports whether key has remaining attempts.
func (l *FailureLimiter) Allowed(key string, max int, window time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) >= window {
		return true
	}
	return e.count < max
}

// Fail records one failed attempt for key.
func (l *FailureLimiter) Fail(key string, window time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) >= window {
		l.entries[key] = &limitEntry{start: now, count: 1}
		return
	}
	e.count++
}

// Reset clears failures for key (called after a successful login).
func (l *FailureLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// RetryAfter returns the remaining window duration for key (approximate).
func (l *FailureLimiter) RetryAfter(key string, window time.Duration) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return 0
	}
	left := window - time.Since(e.start)
	if left < 0 {
		return 0
	}
	return left
}

// SecurityHeaders adds strict security headers to every response.
func SecurityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// Logger logs one line per request with slog.
func Logger(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		// Skip noisy static asset logging when log level is info.
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/media/") {
			return
		}
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", sw.status, "bytes", sw.bytes, "dur_ms", time.Since(start).Milliseconds())
	})
}

// Recoverer converts panics into 500 responses.
func Recoverer(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("panic", "err", rec, "path", r.URL.Path)
				http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// IsHTMX reports whether the request came from htmx.
func IsHTMX(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("HX-Request"), "true")
}

// Flash helpers: redirect with ?ok= or ?err= messages (URL-encoded by net/url).

// SafeNext keeps admin redirect targets local to /admin.
func SafeNext(next string) string {
	if strings.HasPrefix(next, "/admin") && !strings.HasPrefix(next, "//") {
		return next
	}
	return "/admin"
}
