// Package ratelimit provides in-memory token-bucket rate limiting.
//
// Limits are per server process. Behind a load balancer with N servers, the
// effective limit is up to N times the configured one, which is fine for
// abuse protection. If exact global limits become necessary, implement the
// Limiter interface on top of Redis and swap it in at startup; nothing else
// changes.
package ratelimit

import (
	"hash/maphash"
	"net/http"
	"strconv"
	"sync"
	"time"

	"receiptreviews/internal/httpx"
)

// Limiter decides whether an action identified by key may proceed now.
type Limiter interface {
	Allow(key string) bool
}

// bucket is one key's token bucket.
type bucket struct {
	tokens float64
	last   time.Time
}

// shard is a lock-protected slice of the key space. Sharding avoids one
// global mutex becoming a bottleneck under high request rates.
type shard struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

// Bucket is a sharded token-bucket limiter: each key may do `burst` actions
// at once and regains `rate` actions per second.
type Bucket struct {
	rate   float64 // tokens per second
	burst  float64
	seed   maphash.Seed
	shards [64]shard
}

// New returns a limiter allowing `per` actions per `window` per key, with a
// burst of the same size. A non-positive per disables limiting.
func New(per int, window time.Duration) Limiter {
	if per <= 0 {
		return unlimited{}
	}
	b := &Bucket{rate: float64(per) / window.Seconds(), burst: float64(per), seed: maphash.MakeSeed()}
	for i := range b.shards {
		b.shards[i].buckets = make(map[string]*bucket)
	}
	go b.sweep(window)
	return b
}

// Allow consumes one token for key if available.
func (b *Bucket) Allow(key string) bool {
	s := &b.shards[maphash.String(b.seed, key)%uint64(len(b.shards))]
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	bk, ok := s.buckets[key]
	if !ok {
		s.buckets[key] = &bucket{tokens: b.burst - 1, last: now}
		return true
	}
	bk.tokens += now.Sub(bk.last).Seconds() * b.rate
	if bk.tokens > b.burst {
		bk.tokens = b.burst
	}
	bk.last = now
	if bk.tokens < 1 {
		return false
	}
	bk.tokens--
	return true
}

// sweep periodically drops buckets that have refilled completely, so memory
// stays proportional to recently active keys, not all keys ever seen.
func (b *Bucket) sweep(window time.Duration) {
	t := time.NewTicker(window)
	for range t.C {
		cutoff := time.Now().Add(-window)
		for i := range b.shards {
			s := &b.shards[i]
			s.mu.Lock()
			for k, bk := range s.buckets {
				if bk.last.Before(cutoff) {
					delete(s.buckets, k)
				}
			}
			s.mu.Unlock()
		}
	}
}

// unlimited always allows (used when a limit is configured as 0).
type unlimited struct{}

func (unlimited) Allow(string) bool { return true }

// Middleware rejects requests over the limit with 429. keyFn derives the key
// from the request; an empty key skips limiting.
func Middleware(l Limiter, retryAfter time.Duration, keyFn func(*http.Request) string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if k := keyFn(r); k != "" && !l.Allow(k) {
				w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
				httpx.WriteError(w, r, httpx.TooMany("rate_limited", "Too many requests. Please slow down."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
