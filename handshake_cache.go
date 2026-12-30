package main

import (
	"crypto/rand"
	"encoding/binary"
	"net/netip"
	"sync"
	"time"
)

const (
	helloCacheTTL     = 30 * time.Minute
	helloCacheMax     = 1024
	handshakeBurst    = 20.0
	handshakeRefill   = 1.0 // tokens per second
	handshakeIdle     = 10 * time.Minute
	handshakeLimitMax = 1024
	keepaliveMarker   = 0x00
	keepaliveMaxPad   = 31 // random bytes after the marker
	keepaliveMaxBytes = 1 + keepaliveMaxPad
)

// helloCache remembers recent client randoms so a captured Hello cannot be
// replayed from another source address to probe the service or replace the
// active session. Retransmits from the same source reuse the cached Reply.
type helloCache struct {
	mu  sync.Mutex
	m   map[[randSize]byte]helloCacheEntry
	ttl time.Duration
	max int
}

type helloCacheEntry struct {
	src     netip.AddrPort
	v2      bool
	reply   []byte
	expires time.Time
}

type helloCacheState int

const (
	helloFresh helloCacheState = iota
	helloRetry
	helloReplay
)

func newHelloCache() *helloCache {
	return &helloCache{
		m:   make(map[[randSize]byte]helloCacheEntry),
		ttl: helloCacheTTL,
		max: helloCacheMax,
	}
}

// check returns the cached reply for a retransmit from the same source, or
// helloReplay for a known client random seen from another source/version.
func (c *helloCache) check(key [randSize]byte, src netip.AddrPort, v2 bool, now time.Time) ([]byte, helloCacheState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok {
		return nil, helloFresh
	}
	if !now.Before(e.expires) {
		delete(c.m, key)
		return nil, helloFresh
	}
	if e.v2 != v2 || e.src != src {
		return nil, helloReplay
	}
	return append([]byte(nil), e.reply...), helloRetry
}

func (c *helloCache) store(key [randSize]byte, src netip.AddrPort, v2 bool, reply []byte, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= c.max {
		for k, e := range c.m {
			if !now.Before(e.expires) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= c.max {
			var oldest [randSize]byte
			var oldestExp time.Time
			first := true
			for k, e := range c.m {
				if first || e.expires.Before(oldestExp) {
					oldest, oldestExp, first = k, e.expires, false
				}
			}
			if !first {
				delete(c.m, oldest)
			}
		}
	}
	c.m[key] = helloCacheEntry{
		src:     src,
		v2:      v2,
		reply:   append([]byte(nil), reply...),
		expires: now.Add(c.ttl),
	}
}

// handshakeLimiter is a small per-source token bucket applied to handshake
// candidates before HMAC verification.
type handshakeLimiter struct {
	mu     sync.Mutex
	m      map[netip.Addr]*handshakeBucket
	burst  float64
	refill float64
	idle   time.Duration
}

type handshakeBucket struct {
	tokens float64
	last   time.Time
}

func newHandshakeLimiter() *handshakeLimiter {
	return &handshakeLimiter{
		m:      make(map[netip.Addr]*handshakeBucket),
		burst:  handshakeBurst,
		refill: handshakeRefill,
		idle:   handshakeIdle,
	}
}

func (l *handshakeLimiter) allow(addr netip.Addr, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.m[addr]
	if b == nil {
		if len(l.m) >= handshakeLimitMax {
			for k, v := range l.m {
				if now.Sub(v.last) > l.idle {
					delete(l.m, k)
				}
			}
			if len(l.m) >= handshakeLimitMax {
				for k := range l.m {
					delete(l.m, k)
					break
				}
			}
		}
		b = &handshakeBucket{tokens: l.burst, last: now}
		l.m[addr] = b
	} else if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * l.refill
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// handshakeKind classifies a candidate handshake packet. v2 packets have no
// fixed type byte; v1 legacy Hello is still recognized for old clients.
func handshakeKind(pkt []byte) (v2 bool, ok bool) {
	if len(pkt) == helloLen && pkt[0] == msgHello {
		return false, true
	}
	if len(pkt) >= helloV2MinLen && len(pkt) <= helloV2MaxLen {
		return true, true
	}
	return false, false
}

func randUint64() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return uint64(time.Now().UnixNano())
	}
	return binary.BigEndian.Uint64(b[:])
}

func handshakePadding(min, max int) []byte {
	if max < min {
		max = min
	}
	n := min + int(randUint64()%uint64(max-min+1))
	p := make([]byte, n)
	_, _ = rand.Read(p)
	return p
}

// keepaliveInterval returns a randomized keepalive period in [0.75x, 1.25x]
// so the heartbeat does not show a fixed 8-second rhythm.
func keepaliveInterval(base time.Duration) time.Duration {
	if base <= 0 {
		return base
	}
	lo := base * 3 / 4
	span := base / 2
	return lo + time.Duration(randUint64()%uint64(span))
}

func handshakeRetryDelay() time.Duration {
	lo := helloRetryInterval * 3 / 4
	span := helloRetryInterval / 2
	return lo + time.Duration(randUint64()%uint64(span))
}
