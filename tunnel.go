package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log"
	"net"
	"os"
	"sync/atomic"
	"time"
)

const (
	helloRetryInterval = 700 * time.Millisecond
	helloMaxTries      = 5
	livenessPoll       = 500 * time.Millisecond
	maxRxPacket        = 2048
	rxBatchSize        = 16
)

type sendFunc func(pkt []byte, s *session) error

// sealData encrypts payload in place after dstPrefix and fills the 12-byte header.
// dstPrefix must be buf[:headerSize] with capacity for ciphertext+tag.
func sealData(s *session, dstPrefix, payload []byte) []byte {
	ctr := s.nextCtr()
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], ctr)
	out := s.tx.Seal(dstPrefix[:headerSize], nonce[:], payload, nil)
	out[0] = msgData
	out[1], out[2], out[3] = 0, 0, 0
	binary.BigEndian.PutUint64(out[4:headerSize], ctr)
	return out
}

// openData authenticates and decrypts a data packet, updating the replay window.
func openData(s *session, pkt []byte) ([]byte, bool) {
	if len(pkt) < headerSize+tagSize || pkt[0] != msgData {
		stats.rxBad.Add(1)
		return nil, false
	}
	ctr := binary.BigEndian.Uint64(pkt[4:headerSize])
	if !s.rxWin.Check(ctr) {
		stats.rxReplay.Add(1)
		return nil, false
	}
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], ctr)
	pt, err := s.rx.Open(pkt[headerSize:headerSize], nonce[:], pkt[headerSize:], nil)
	if err != nil {
		stats.rxAuthFail.Add(1)
		return nil, false
	}
	s.rxWin.Commit(ctr)
	return pt, true
}

// txLoop moves packets from the tun device into the tunnel. The tun fd is
// wrapped in an os.File so the runtime netpoller wakes the goroutine when a
// packet is ready: one read syscall per packet instead of poll()+read(), and
// no busy looping when idle.
func txLoop(st *atomic.Pointer[session], tunFd, mtu int, keepalive time.Duration, send sendFunc) error {
	buf := make([]byte, headerSize+mtu+tagSize)
	f := os.NewFile(uintptr(tunFd), "tun")
	if f == nil {
		return errors.New("tun: invalid fd")
	}
	if keepalive > 0 {
		// Keepalives are sent on their own timer instead of being piggybacked
		// on the tun read loop, which can now block unconditionally.
		go func() {
			t := time.NewTicker(keepalive)
			defer t.Stop()
			for range t.C {
				s := st.Load()
				if s == nil {
					continue
				}
				var kb [headerSize + tagSize]byte
				out := sealData(s, kb[:headerSize], nil)
				stats.keepaliveTx.Add(1)
				if err := send(out, s); err != nil {
					stats.txErrors.Add(1)
				}
			}
		}()
	}
	for {
		n, err := f.Read(buf[headerSize : headerSize+mtu])
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			return err
		}
		if n <= 0 {
			continue
		}
		s := st.Load()
		if s == nil {
			continue
		}
		out := sealData(s, buf[:headerSize], buf[headerSize:headerSize+n])
		stats.txPackets.Add(1)
		if err := send(out, s); err != nil {
			stats.txErrors.Add(1)
		}
	}
}

// clientRx owns all client-side handshake and receive state.
func clientRx(st *atomic.Pointer[session], conn *net.UDPConn, psk []byte, tunFd int, keepalive time.Duration) {
	ur := newUDPReader(conn, rxBatchSize)
	var (
		cr        [randSize]byte
		pending   bool
		tries     int
		nextHello time.Time
		lastRecv  time.Time
	)
	deadAfter := keepalive*3 + 2*time.Second
	if deadAfter < 5*time.Second {
		deadAfter = 5 * time.Second
	}

	sendHello := func(now time.Time, fresh bool) {
		if fresh {
			if _, err := rand.Read(cr[:]); err != nil {
				log.Fatalf("mtun: rand: %v", err)
			}
			tries = 0
		}
		_, _ = conn.Write(buildHello(psk, cr[:]))
		pending = true
		tries++
		nextHello = now.Add(helloRetryInterval)
	}

	now := time.Now()
	sendHello(now, true)
	dl := nextHello
	_ = conn.SetReadDeadline(dl)
	// rearm updates the single outstanding read deadline: on timeout, on
	// handshake changes and (while data is flowing) only when the current
	// deadline gets within half a poll interval. This keeps deadline timers
	// and time.Now() calls off the per-packet path.
	rearm := func(now time.Time) {
		if st.Load() == nil {
			dl = nextHello
		} else {
			dl = now.Add(livenessPoll)
		}
		_ = conn.SetReadDeadline(dl)
	}
	pktsSinceClock := 0

	for {
		s := st.Load()
		n, err := ur.ReadBatch()
		if err == nil {
			for k := 0; k < n; k++ {
				rxBuf := ur.Packet(k)
				if len(rxBuf) == 0 {
					continue
				}
				got := false
				switch {
				case rxBuf[0] == msgReply && len(rxBuf) == replyLen && pending && validReply(psk, rxBuf, cr[:]):
					now = time.Now()
					sr := rxBuf[1+randSize : 1+2*randSize]
					if ns, e := newSession(psk, cr[:], sr, false); e == nil {
						st.Store(ns)
						s = ns
						lastRecv = now
						pktsSinceClock = 0
						pending = false
						tries = 0
						stats.handshakeOK.Add(1)
						rearm(now)
						log.Printf("mtun: session established with server %s", conn.RemoteAddr())
					}
				case rxBuf[0] == msgData:
					if s != nil {
						if pt, ok := openData(s, rxBuf); ok {
							got = true
							if len(pt) > 0 {
								stats.rxPackets.Add(1)
								if err := tunWrite(tunFd, pt); err != nil {
									stats.tunWriteErr.Add(1)
								}
							}
						}
					} else {
						stats.rxNoSession.Add(1)
					}
				}
				if got {
					pktsSinceClock++
					if pktsSinceClock >= 128 {
						pktsSinceClock = 0
						now = time.Now()
						lastRecv = now
						if now.Add(livenessPoll / 2).After(dl) {
							rearm(now)
						}
					}
				}
			}
			continue
		}

		now = time.Now()
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			// e.g. ECONNREFUSED from an ICMP port-unreachable; avoid busy looping.
			time.Sleep(50 * time.Millisecond)
			now = time.Now()
		} else if pktsSinceClock > 0 {
			lastRecv = now
			pktsSinceClock = 0
		}
		if st.Load() == nil {
			if !now.Before(nextHello) {
				if tries >= helloMaxTries {
					sendHello(now, true)
				} else {
					sendHello(now, false)
				}
			}
		} else if now.Sub(lastRecv) > deadAfter {
			st.Store(nil)
			pending = false
			sendHello(now, true)
			stats.handshakeFail.Add(1)
			log.Printf("mtun: session timed out, re-handshaking")
		}
		rearm(now)
	}
}

// serverRx handles hello handshakes, inbound data, and keepalive echoes.
func serverRx(st *atomic.Pointer[session], conn *net.UDPConn, psk []byte, tunFd int) {
	buf := make([]byte, maxRxPacket)
	for {
		n, src, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		if n < 1 {
			continue
		}
		switch buf[0] {
		case msgHello:
			if n != helloLen || !validHello(psk, buf[:n]) {
				continue
			}
			cr := make([]byte, randSize)
			copy(cr, buf[1:1+randSize])
			var sr [randSize]byte
			if _, err := rand.Read(sr[:]); err != nil {
				continue
			}
			s, err := newSession(psk, cr, sr[:], true)
			if err != nil {
				continue
			}
			s.peer = src
			st.Store(s)
			stats.handshakeOK.Add(1)
			_, _ = conn.WriteToUDPAddrPort(buildReply(psk, cr, sr[:]), src)
			log.Printf("mtun: session established with client %s", src)
		case msgData:
			s := st.Load()
			if s == nil || s.peer != src {
				stats.rxNoSession.Add(1)
				continue
			}
			if pt, ok := openData(s, buf[:n]); ok {
				if len(pt) == 0 {
					var kb [headerSize + tagSize]byte
					out := sealData(s, kb[:headerSize], nil)
					stats.keepaliveTx.Add(1)
					if _, err := conn.WriteToUDPAddrPort(out, s.peer); err != nil {
						stats.txErrors.Add(1)
					}
					continue
				}
				stats.rxPackets.Add(1)
				if err := tunWrite(tunFd, pt); err != nil {
					stats.tunWriteErr.Add(1)
				}
			}
		}
	}
}
