package httpapi

import (
	"net"
	"strings"
	"sync"
	"time"
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

// ipRateLimiter is a lightweight, zero-dependency per-IP fixed-window rate limiter
// protecting public auth / QR-signer endpoints against burst abuse and Chromium OOM.
type ipRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
}

func newIPRateLimiter() *ipRateLimiter {
	return &ipRateLimiter{buckets: map[string]*rateBucket{}}
}

func clientIPFromRequest(r *Request) string {
	if r == nil {
		return "unknown"
	}
	for _, hdr := range []string{"X-Real-IP", "X-Forwarded-For"} {
		raw := strings.TrimSpace(r.Header.Get(hdr))
		if raw == "" {
			continue
		}
		if idx := strings.IndexByte(raw, ','); idx >= 0 {
			raw = strings.TrimSpace(raw[:idx])
		}
		if raw != "" {
			return raw
		}
	}
	if r.Request != nil {
		if host, _, err := net.SplitHostPort(strings.TrimSpace(r.Request.RemoteAddr)); err == nil && host != "" {
			return host
		}
		if addr := strings.TrimSpace(r.Request.RemoteAddr); addr != "" {
			return addr
		}
	}
	return "unknown"
}

// Allow checks whether the request key is within (limit per window).
func (l *ipRateLimiter) Allow(scope, ip string, limit int, window time.Duration) bool {
	if l == nil || limit <= 0 || window <= 0 {
		return true
	}
	now := time.Now()
	key := scope + "|" + ip

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 2048 {
		for k, b := range l.buckets {
			if !now.Before(b.resetAt) {
				delete(l.buckets, k)
			}
		}
	}
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		l.buckets[key] = &rateBucket{count: 1, resetAt: now.Add(window)}
		return true
	}
	if b.count >= limit {
		return false
	}
	b.count++
	return true
}
