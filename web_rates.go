package main

import (
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Throughput history shared by every open console and kept across page
// reloads. One sampler reads only two sysfs counters per second; browsers
// still poll /api/rates every 5s and fetch just the new points.
const (
	rateStep     = time.Second
	rateWindow   = 15 * time.Minute
	rateCapacity = int(rateWindow / rateStep) // 900 one-second slots
)

// ratePoint matches the browser RatePoint wire shape.
type ratePoint struct {
	At   int64   `json:"at"`
	Up   float64 `json:"up"`
	Down float64 `json:"down"`
}

type rateSampler struct {
	mu     sync.Mutex
	ring   [rateCapacity]ratePoint
	next   int
	count  int
	now    func() time.Time
	read   func() (rx, tx uint64, ok bool)
	have   bool
	prevAt time.Time
	prevRx uint64
	prevTx uint64
}

func newRateSampler(a *webApp) *rateSampler {
	s := &rateSampler{now: func() time.Time { return a.now() }}
	s.read = func() (uint64, uint64, bool) {
		conf := a.readTunConf()
		base := "/sys/class/net/" + conf.Tun + "/statistics/"
		rx, ok1 := readUint64File(base + "rx_bytes")
		tx, ok2 := readUint64File(base + "tx_bytes")
		return rx, tx, ok1 && ok2
	}
	return s
}

func readUint64File(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// run samples once per second until the process exits.
func (s *rateSampler) run() {
	t := time.NewTicker(rateStep)
	defer t.Stop()
	for range t.C {
		s.sample()
	}
}

func roundRate(v float64) float64 {
	return math.Round(v*100) / 100
}

// sample records one point from the TUN byte counters. Counter resets and
// unavailable interfaces drop the baseline instead of producing bogus spikes.
func (s *rateSampler) sample() {
	now := s.now()
	rx, tx, ok := s.read()
	if !ok {
		s.mu.Lock()
		s.have = false
		s.mu.Unlock()
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.have {
		elapsed := now.Sub(s.prevAt).Seconds()
		if elapsed >= 0.5 && elapsed <= 5 && rx >= s.prevRx && tx >= s.prevTx {
			p := ratePoint{
				At:   now.UnixMilli(),
				Up:   roundRate(float64(tx-s.prevTx) * 8 / elapsed / 1e6),
				Down: roundRate(float64(rx-s.prevRx) * 8 / elapsed / 1e6),
			}
			s.ring[s.next] = p
			s.next = (s.next + 1) % rateCapacity
			if s.count < rateCapacity {
				s.count++
			}
		}
	}
	s.prevAt, s.prevRx, s.prevTx, s.have = now, rx, tx, true
}

// snapshot returns points newer than since in chronological order.
func (s *rateSampler) snapshot(since int64) []ratePoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ratePoint, 0, s.count)
	start := (s.next - s.count + rateCapacity) % rateCapacity
	for i := 0; i < s.count; i++ {
		p := s.ring[(start+i)%rateCapacity]
		if p.At > since {
			out = append(out, p)
		}
	}
	return out
}

func (a *webApp) handleRates(w *webResp, r *webReq) {
	var since int64
	if q, err := url.ParseQuery(r.RawQuery); err == nil {
		if v, err := strconv.ParseInt(q.Get("since"), 10, 64); err == nil && v > 0 {
			since = v
		}
	}
	writeJSON(w, statusOK, map[string]any{
		"points":  a.rates.snapshot(since),
		"now":     a.now().UnixMilli(),
		"step_ms": rateStep.Milliseconds(),
	})
}
