package main

import (
	"fmt"
	"testing"
	"time"
)

func TestParseProcStats(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 30, 0, time.UTC)
	raw := fmt.Sprintf(`role=client
pid=1234
started=%d
updated=%d
tx_packets=10
tx_errors=1
keepalive_tx=3
rx_packets=20
rx_replay=2
rx_auth_fail=4
rx_no_session=5
rx_bad=6
tun_write_err=7
handshake_ok=8
handshake_timeout=9
`, now.Unix()-90, now.Unix()-2)

	p := parseProcStats(raw, now)
	if !p.Present || p.Role != "client" || p.PID != 1234 || p.UptimeSec != 90 {
		t.Fatalf("header: %+v", p)
	}
	if p.TxPackets != 10 || p.TxErrors != 1 || p.KeepaliveTx != 3 || p.RxPackets != 20 ||
		p.RxReplay != 2 || p.RxAuthFail != 4 || p.RxNoSession != 5 || p.RxBad != 6 ||
		p.TunWriteErr != 7 || p.HandshakeOK != 8 || p.HandshakeTimeout != 9 {
		t.Fatalf("counters: %+v", p)
	}

	// A snapshot older than 3 intervals must be treated as absent.
	stale := fmt.Sprintf("role=client\npid=1\nupdated=%d\nrx_packets=5\n", now.Unix()-16)
	if p := parseProcStats(stale, now); p.Present {
		t.Fatalf("stale snapshot should not be present: %+v", p)
	}
	if p := parseProcStats("", now); p.Present {
		t.Fatalf("empty snapshot should not be present: %+v", p)
	}
}

func TestWebCacheTTLAndClear(t *testing.T) {
	c := newWebCache()
	t0 := time.Unix(1000, 0)
	calls := 0
	fn := func() (string, error) {
		calls++
		return fmt.Sprintf("v%d", calls), nil
	}

	v, err := c.get("k", t0, 10*time.Second, fn)
	if err != nil || v != "v1" || calls != 1 {
		t.Fatalf("first get: %q err=%v calls=%d", v, err, calls)
	}
	v, _ = c.get("k", t0.Add(9*time.Second), 10*time.Second, fn)
	if v != "v1" || calls != 1 {
		t.Fatalf("cached get should not call fn: %q calls=%d", v, calls)
	}
	v, _ = c.get("k", t0.Add(10*time.Second), 10*time.Second, fn)
	if v != "v2" || calls != 2 {
		t.Fatalf("expired entry should refetch: %q calls=%d", v, calls)
	}
	c.clear()
	v, _ = c.get("k", t0.Add(11*time.Second), 10*time.Second, fn)
	if v != "v3" || calls != 3 {
		t.Fatalf("cleared entry should refetch: %q calls=%d", v, calls)
	}

	// Errors must not be cached.
	errCalls := 0
	fail := func() (string, error) {
		errCalls++
		return "", fmt.Errorf("boom")
	}
	if _, err := c.get("bad", t0, 10*time.Second, fail); err == nil {
		t.Fatal("expected error")
	}
	if _, err := c.get("bad", t0, 10*time.Second, fail); err == nil || errCalls != 2 {
		t.Fatalf("error result should not be cached: errCalls=%d", errCalls)
	}
}
