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

	txMu  sync.Mutex
	txCtr uint64

	peer netip.AddrPort // server side only
}

func (s *session) nextCtr() uint64 {
	s.txMu.Lock()
	s.txCtr++
	c := s.txCtr
	s.txMu.Unlock()
	return c
}

// replayWindow is a 2048-bit sliding anti-replay window.
// Bit i corresponds to counter (last - i).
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
	d := w.last - ctr
	if d >= winBits {
		return false
	}
	return w.bits[d/64]&(uint64(1)<<(d%64)) == 0
}

// Commit marks ctr as seen. Call only after successful authentication.
func (w *replayWindow) Commit(ctr uint64) {
	if ctr == 0 {
		return
	}
	if ctr > w.last {
		diff := ctr - w.last
		if diff >= winBits {
			w.bits = [winWords]uint64{}
		} else {
			shiftLeft(&w.bits, diff)
		}
		w.last = ctr
		w.bits[0] |= 1
		return
	}
	d := w.last - ctr
	if d < winBits {
		w.bits[d/64] |= uint64(1) << (d % 64)
	}
}

func shiftLeft(bits *[winWords]uint64, n uint64) {
	ws := int(n / 64)
	bs := uint(n % 64)
	for i := winWords - 1; i >= 0; i-- {
		var v uint64
		if i >= ws {
			v = bits[i-ws] << bs
			if bs > 0 && i-ws-1 >= 0 {
				v |= bits[i-ws-1] >> (64 - bs)
			}
		}
		bits[i] = v
	}
}
