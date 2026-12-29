package main

import (
	"context"
	"strings"
	"sync"
	"time"
)

// TTLs for the web console's shell-outs. The browser polls /api/status every
// 5s; without caching each poll forks ~11 short-lived processes (uci, ubus,
// ip, logread) on the router's single 580MHz core. Configuration lookups
// change only through the console (which clears the cache), while routing /
// interface / log reads are allowed to be a few seconds stale.
const (
	cacheTTLConfig  = 5 * time.Minute
	cacheTTLDynamic = 15 * time.Second
)

type cacheEntry struct {
	val string
	exp time.Time
}

type webCache struct {
	mu sync.Mutex
	m  map[string]cacheEntry
}

func newWebCache() *webCache {
	return &webCache{m: map[string]cacheEntry{}}
}

// get returns a cached value if it is still fresh, otherwise runs fn and
// stores a successful result for ttl. The clock is injected (a.now) so tests
// keep deterministic time.
func (c *webCache) get(key string, now time.Time, ttl time.Duration, fn func() (string, error)) (string, error) {
	if c == nil {
		return fn()
	}
	c.mu.Lock()
	if e, ok := c.m[key]; ok && now.Before(e.exp) {
		c.mu.Unlock()
		return e.val, nil
	}
	c.mu.Unlock()

	v, err := fn()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]cacheEntry{}
	}
	c.m[key] = cacheEntry{val: v, exp: now.Add(ttl)}
	c.mu.Unlock()
	return v, nil
}

func (c *webCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.m = map[string]cacheEntry{}
	c.mu.Unlock()
}

// cachedRun runs a command through a.run with a TTL cache keyed by argv.
func (a *webApp) cachedRun(ctx context.Context, ttl time.Duration, name string, args ...string) (string, error) {
	key := name + "\x00" + strings.Join(args, "\x00")
	return a.cache.get(key, a.now(), ttl, func() (string, error) {
		return a.run(ctx, name, args...)
	})
}

func (a *webApp) cachedRunS(ctx context.Context, ttl time.Duration, name string, args ...string) string {
	out, err := a.cachedRun(ctx, ttl, name, args...)
	if err != nil {
		return ""
	}
	return out
}
