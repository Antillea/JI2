package main

import (
	"crypto/cipher"
	"net/netip"
	"sync"
)

const (
	winBits  = 2048
	winWords = winBits / 64
)

// session holds the per-handshake cipher state for one direction pair.
// tx is used by the local sender, rx by the local receiver.
type session struct {
	tx, rx cipher.AEAD
	rxWin  replayWindow
	txMu   sync.Mutex
	txCtr  uint64

	// v2 marks the hardened wire format (random-padded handshake + masked data
	// header). v1 sessions are accepted on the server only for compatibility
	// with older router clients.
	v2     bool
	txMask [headerSize]byte
	rxMask [headerSize]byte
	cr     [randSize]byte // client random that created this session
	peer   netip.AddrPort // server side only
}

func (s *session) nextCtr() uint64 {
	s.txMu.Lock()
	s.txCtr++
	c := s.txCtr
	s.txMu.Unlock()
	return c
}

// replayWindow is a 2048-slot circular anti-replay window. Slot ctr%winBits
// records "counter ctr was seen" and is meaningful only for counters in
// [last-winBits+1, last]. Advancing by one is O(1) (no 32-word shift); a
// forward gap only clears the skipped slots.
type replayWindow struct {
	last uint64
	bits [winWords]uint64
}

// Check reports whether ctr is fresh. It does not modify the window.
func (w *replayWindow) Check(ctr uint64) bool {
	if ctr == 0 {
		return false
	}
	if ctr > w.last {
		return true
	}
	if w.last-ctr >= winBits {
		return false
	}
	i := ctr % winBits
	return w.bits[i/64]&(uint64(1)<<(i%64)) == 0
}

// Commit marks ctr as seen. Call only after successful authentication.
func (w *replayWindow) Commit(ctr uint64) {
	if ctr == 0 {
		return
	}
	if ctr > w.last {
		if ctr-w.last >= winBits {
			w.bits = [winWords]uint64{}
		} else {
			// Clear slots for counters skipped between the old and new last.
			for c := w.last + 1; c < ctr; c++ {
				i := c % winBits
				w.bits[i/64] &^= uint64(1) << (i % 64)
			}
		}
		w.last = ctr
		i := ctr % winBits
		w.bits[i/64] |= uint64(1) << (i % 64)
		return
	}
	if w.last-ctr < winBits {
		i := ctr % winBits
		w.bits[i/64] |= uint64(1) << (i % 64)
	}
}
