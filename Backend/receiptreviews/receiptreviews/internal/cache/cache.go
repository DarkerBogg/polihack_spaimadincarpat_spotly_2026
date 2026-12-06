// Package cache is a small in-process TTL cache with request coalescing.
//
// It sits in front of the hottest public reads (nearby search, location
// details). Thousands of phones in one city asking for the same area within a
// few seconds become a single database query. Entries are per server and
// expire after a short TTL, so staleness is bounded and no invalidation
// protocol between servers is needed.
package cache

import (
	"context"
	"hash/maphash"
	"sync"
	"time"
)

// entry is one cached value.
type entry[V any] struct {
	val     V
	expires time.Time
}

// call is an in-flight load that concurrent requests for the same key share.
type call[V any] struct {
	done chan struct{}
	val  V
	err  error
}

// shard holds part of the key space under its own lock.
type shard[V any] struct {
	mu       sync.Mutex
	items    map[string]entry[V]
	inflight map[string]*call[V]
}

// Cache maps string keys to values of type V.
type Cache[V any] struct {
	ttl      time.Duration
	perShard int
	seed     maphash.Seed
	shards   [32]shard[V]
}

// New creates a cache holding at most maxEntries values for ttl each.
func New[V any](ttl time.Duration, maxEntries int) *Cache[V] {
	c := &Cache[V]{ttl: ttl, seed: maphash.MakeSeed()}
	c.perShard = maxEntries/len(c.shards) + 1
	for i := range c.shards {
		c.shards[i].items = make(map[string]entry[V])
		c.shards[i].inflight = make(map[string]*call[V])
	}
	return c
}

func (c *Cache[V]) shard(key string) *shard[V] {
	return &c.shards[maphash.String(c.seed, key)%uint64(len(c.shards))]
}

// GetOrLoad returns the cached value for key, or calls load once (even if
// many goroutines ask at the same time) and caches its result. Errors are
// not cached.
func (c *Cache[V]) GetOrLoad(ctx context.Context, key string, load func(context.Context) (V, error)) (V, error) {
	s := c.shard(key)
	now := time.Now()
	s.mu.Lock()
	if e, ok := s.items[key]; ok && now.Before(e.expires) {
		s.mu.Unlock()
		return e.val, nil
	}
	if cl, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-cl.done:
			return cl.val, cl.err
		case <-ctx.Done():
			var zero V
			return zero, ctx.Err()
		}
	}
	cl := &call[V]{done: make(chan struct{})}
	s.inflight[key] = cl
	s.mu.Unlock()

	// Detach from the caller's cancellation so one impatient client cannot
	// fail the load for everyone waiting on it; keep a hard upper bound.
	loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	cl.val, cl.err = load(loadCtx)
	cancel()

	s.mu.Lock()
	delete(s.inflight, key)
	if cl.err == nil {
		if len(s.items) >= c.perShard {
			c.evict(s, now)
		}
		s.items[key] = entry[V]{val: cl.val, expires: now.Add(c.ttl)}
	}
	s.mu.Unlock()
	close(cl.done)
	return cl.val, cl.err
}

// Delete removes key (e.g. after the owner edits a location).
func (c *Cache[V]) Delete(key string) {
	s := c.shard(key)
	s.mu.Lock()
	delete(s.items, key)
	s.mu.Unlock()
}

// evict makes room in a full shard: drop expired entries, and if none were
// expired drop an arbitrary quarter (Go map iteration order is random, so
// this approximates random eviction). Caller holds s.mu.
func (c *Cache[V]) evict(s *shard[V], now time.Time) {
	for k, e := range s.items {
		if !now.Before(e.expires) {
			delete(s.items, k)
		}
	}
	if len(s.items) < c.perShard {
		return
	}
	drop := len(s.items) / 4
	for k := range s.items {
		if drop == 0 {
			break
		}
		delete(s.items, k)
		drop--
	}
}
