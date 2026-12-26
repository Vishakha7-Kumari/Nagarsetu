package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// limiter is a token bucket per client address.
type limiter struct {
	mu        sync.Mutex
	perMinute float64
	buckets   map[string]bucket
	now       func() time.Time
}

type bucket struct {
	tokens float64
	seen   time.Time
}

// newLimiter allows bursts of perMinute requests, refilled over a minute.
// Zero or less means no limit.
func newLimiter(perMinute int) *limiter {
	return &limiter{perMinute: float64(perMinute), buckets: map[string]bucket{}, now: time.Now}
}

func (l *limiter) allow(client string) bool {
	if l.perMinute <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.buckets) >= 10_000 {
		for key, b := range l.buckets { // idle buckets are full again, so forget them
			if now.Sub(b.seen) > time.Minute {
				delete(l.buckets, key)
			}
		}
	}
	b, ok := l.buckets[client]
	if !ok {
		b.tokens = l.perMinute
	} else {
		b.tokens = min(l.perMinute, b.tokens+now.Sub(b.seen).Minutes()*l.perMinute)
	}
	b.seen = now
	allowed := b.tokens >= 1
	if allowed {
		b.tokens--
	}
	l.buckets[client] = b
	return allowed
}

// clientIP uses the connection address; forwarding headers can be forged.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// commissioner guards an action with the shared key, when one is configured.
func (a *api) commissioner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.opts.commissionerKey != "" {
			given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			// Hashing first makes the comparison independent of length.
			got, want := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(a.opts.commissionerKey))
			if !ok || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, http.StatusUnauthorized, "commissioner key required")
				return
			}
		}
		next(w, r)
	}
}
