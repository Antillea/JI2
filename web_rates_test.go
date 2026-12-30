package main

import (
	"strconv"
	"testing"
	"time"
)

func TestRateSamplerSamplesFiltersAndResets(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	cur := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return cur }
	s := a.rates

	var rx, tx uint64 = 1_000, 500
	readOK := true
	s.read = func() (uint64, uint64, bool) {
		if !readOK {
			return 0, 0, false
		}
		return rx, tx, true
	}

	// First observation only establishes the baseline.
	s.sample()
	if got := s.snapshot(0); len(got) != 0 {
		t.Fatalf("baseline should not append a point: %+v", got)
	}

	// 1 MB/s down and 250 KB/s up over one second => 8 Mbps / 2 Mbps.
	cur = cur.Add(time.Second)
	rx += 1_000_000
	tx += 250_000
	s.sample()
	pts := s.snapshot(0)
	if len(pts) != 1 {
		t.Fatalf("want 1 point, got %d", len(pts))
	}
	if pts[0].At != cur.UnixMilli() || pts[0].Down != 8 || pts[0].Up != 2 {
		t.Fatalf("unexpected point: %+v", pts[0])
	}
	if got := s.snapshot(cur.UnixMilli()); len(got) != 0 {
		t.Fatalf("since=At should exclude the point, got %d", len(got))
	}

	// Counter reset must not create a negative/overflow spike; the next sample
	// uses the reset counters as its baseline.
	cur = cur.Add(time.Second)
	rx, tx = 0, 0
	s.sample()
	if got := s.snapshot(0); len(got) != 1 {
		t.Fatalf("counter reset appended a point: %+v", got)
	}
	cur = cur.Add(time.Second)
	rx, tx = 500_000, 125_000
	s.sample()
	pts = s.snapshot(0)
	if len(pts) != 2 || pts[1].Down != 4 || pts[1].Up != 1 {
		t.Fatalf("post-reset point wrong: %+v", pts)
	}

	// Interface unavailable resets the baseline as well.
	cur = cur.Add(time.Second)
	readOK = false
	s.sample()
	cur = cur.Add(time.Second)
	readOK = true
	s.sample()
	if got := s.snapshot(0); len(got) != 2 {
		t.Fatalf("unavailable interval appended a point: %+v", got)
	}
}

func TestRateSamplerKeepsFifteenMinuteRing(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	cur := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return cur }
	s := a.rates
	rx, tx := uint64(0), uint64(0)
	s.read = func() (uint64, uint64, bool) { return rx, tx, true }
	s.sample()
	for i := 0; i < rateCapacity+25; i++ {
		cur = cur.Add(time.Second)
		rx += 125_000
		tx += 125_000
		s.sample()
	}
	pts := s.snapshot(0)
	if len(pts) != rateCapacity {
		t.Fatalf("ring size = %d, want %d", len(pts), rateCapacity)
	}
	if pts[0].At != cur.Add(-time.Duration(rateCapacity-1)*time.Second).UnixMilli() {
		t.Fatalf("oldest point at = %d, want %d", pts[0].At, cur.Add(-time.Duration(rateCapacity-1)*time.Second).UnixMilli())
	}
	if pts[len(pts)-1].At != cur.UnixMilli() {
		t.Fatalf("newest point at = %d, want %d", pts[len(pts)-1].At, cur.UnixMilli())
	}
	if pts[0].Down != 1 || pts[0].Up != 1 {
		t.Fatalf("rate value = %+v, want 1 Mbps both ways", pts[0])
	}
}

func TestWebRatesEndpoint(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	cur := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return cur }
	rx, tx := uint64(1_000), uint64(500)
	a.rates.read = func() (uint64, uint64, bool) { return rx, tx, true }

	wc := newWebClient(t, a.routes())
	if code, _ := wc.do("GET", "/api/rates", nil, false); code != 401 {
		t.Fatalf("rates without login: %d", code)
	}
	wc.login("admin")

	code, m := wc.do("GET", "/api/rates", nil, false)
	if code != 200 {
		t.Fatalf("rates: %d %v", code, m)
	}
	if pts, ok := m["points"].([]any); !ok || len(pts) != 0 {
		t.Fatalf("empty points should be an array, got %#v", m["points"])
	}
	if m["now"].(float64) != float64(cur.UnixMilli()) || m["step_ms"].(float64) != 1000 {
		t.Fatalf("rates metadata: %v", m)
	}

	a.rates.sample()
	cur = cur.Add(time.Second)
	rx += 1_000_000
	tx += 250_000
	a.rates.sample()
	code, m = wc.do("GET", "/api/rates", nil, false)
	if code != 200 {
		t.Fatalf("rates after sample: %d %v", code, m)
	}
	pts := m["points"].([]any)
	if len(pts) != 1 {
		t.Fatalf("want 1 sample, got %v", pts)
	}
	first := pts[0].(map[string]any)
	if first["at"].(float64) != float64(cur.UnixMilli()) || first["down"].(float64) != 8 || first["up"].(float64) != 2 {
		t.Fatalf("sample payload: %v", first)
	}

	// Delta polling with ?since= must exclude already delivered timestamps.
	code, m = wc.do("GET", "/api/rates?since="+strconv.FormatInt(cur.UnixMilli(), 10), nil, false)
	if code != 200 {
		t.Fatalf("rates since: %d %v", code, m)
	}
	if got := m["points"].([]any); len(got) != 0 {
		t.Fatalf("since filter returned duplicates: %v", got)
	}
}
