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
	helloV2MaxTries    = 2 // try v2 first, then fall back to legacy v1
	helloMaxTries      = 5
	livenessPoll       = 500 * time.Millisecond
	maxRxPacket        = 2048
	rxBatchSize        = 16
)

type sendFunc func(pkt []byte, s *session) error

// sealData encrypts payload in place after dstPrefix and fills the 12-byte header.
// dstPrefix must be buf[:headerSize] with capacity for ciphertext+tag.
// v2 masks the header/counter so there is no fixed type byte or plaintext counter.
func sealData(s *session, dstPrefix, payload []byte) []byte {
	ctr := s.nextCtr()
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], ctr)
	out := s.tx.Seal(dstPrefix[:headerSize], nonce[:], payload, nil)
	if s.v2 {
		var cb [8]byte
		binary.BigEndian.PutUint64(cb[:], ctr)
		for i := 0; i < 4; i++ {
			out[i] = s.txMask[i] ^ cb[4+i]
		}
		for i := 0; i < 8; i++ {
			out[4+i] = s.txMask[4+i] ^ cb[i]
		}
	} else {
		out[0] = msgData
		out[1], out[2], out[3] = 0, 0, 0
		binary.BigEndian.PutUint64(out[4:headerSize], ctr)
	}
	return out
}

// openData authenticates and decrypts a data packet, updating the replay window.
func openData(s *session, pkt []byte) ([]byte, bool) {
	if len(pkt) < headerSize+tagSize {
		stats.rxBad.Add(1)
		return nil, false
	}
	var ctr uint64
	if s.v2 {
		var cb [8]byte
		for i := 0; i < 8; i++ {
			cb[i] = pkt[4+i] ^ s.rxMask[4+i]
		}
		for i := 0; i < 4; i++ {
			if pkt[i] != s.rxMask[i]^cb[4+i] {
				stats.rxBad.Add(1)
				return nil, false
			}
		}
		ctr = binary.BigEndian.Uint64(cb[:])
	} else {
		if pkt[0] != msgData {
			stats.rxBad.Add(1)
			return nil, false
		}
		ctr = binary.BigEndian.Uint64(pkt[4:headerSize])
	}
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

func keepalivePayload(buf []byte) []byte {
	n := 1 + int(randUint64()%uint64(keepaliveMaxBytes))
	buf[0] = keepaliveMarker
	if n > 1 {
		_, _ = rand.Read(buf[1:n])
	}
	return buf[:n]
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
		// Keepalives are sent on their own timer with a randomized period and,
		// for v2, a randomized encrypted payload so there is no fixed 8s/28B
		// heartbeat fingerprint.
		go func() {
			timer := time.NewTimer(keepaliveInterval(keepalive))
			defer timer.Stop()
			for {
				<-timer.C
				if s := st.Load(); s != nil {
					var kb [headerSize + keepaliveMaxBytes + tagSize]byte
					var payload []byte
					if s.v2 {
						payload = keepalivePayload(kb[headerSize : headerSize+keepaliveMaxBytes])
					}
					out := sealData(s, kb[:headerSize], payload)
					stats.keepaliveTx.Add(1)
					if err := send(out, s); err != nil {
						stats.txErrors.Add(1)
					}
				}
				timer.Reset(keepaliveInterval(keepalive))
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

// clientRx owns all client-side handshake and receive state. It prefers the
// hardened v2 handshake and falls back to legacy v1 after a short timeout so
// routers can be upgraded before the VPS.
func clientRx(st *atomic.Pointer[session], conn *net.UDPConn, psk []byte, tunFd int, keepalive time.Duration) {
	ur := newUDPReader(conn, rxBatchSize)
	var (
		cr        [randSize]byte
		pending   bool
		modeV2    bool
		helloPkt  []byte
		tries     int
		nextHello time.Time
		lastRecv  time.Time
	)
	deadAfter := keepalive*3 + 2*time.Second
	if deadAfter < 5*time.Second {
		deadAfter = 5 * time.Second
	}

	sendFresh := func(now time.Time, v2 bool) {
		if _, err := rand.Read(cr[:]); err != nil {
			log.Fatalf("mtun: rand: %v", err)
		}
		modeV2 = v2
		if v2 {
			helloPkt = buildHelloV2(psk, cr[:], handshakePadding(handshakePadMin, handshakePadMax))
		} else {
			helloPkt = buildHello(psk, cr[:])
		}
		_, _ = conn.Write(helloPkt)
		pending = true
		tries = 1
		nextHello = now.Add(handshakeRetryDelay())
	}
	sendRetry := func(now time.Time) {
		if modeV2 && tries >= helloV2MaxTries {
			sendFresh(now, false)
			return
		}
		if !modeV2 && tries >= helloMaxTries {
			sendFresh(now, true)
			return
		}
		_, _ = conn.Write(helloPkt)
		tries++
		nextHello = now.Add(handshakeRetryDelay())
	}

	now := time.Now()
	sendFresh(now, true)
	var dl time.Time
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
	_ = conn.SetReadDeadline(nextHello)
	pktsSinceClock := 0

	for {
		n, err := ur.ReadBatch()
		if err == nil {
			for k := 0; k < n; k++ {
				rxBuf := ur.Packet(k)
				if len(rxBuf) == 0 {
					continue
				}
				got := false
				if s := st.Load(); s != nil {
					if pt, ok := openData(s, rxBuf); ok {
						got = true
						if len(pt) > 0 {
							if s.v2 && pt[0] == keepaliveMarker {
								// padded keepalive: only proves liveness
							} else {
								stats.rxPackets.Add(1)
								if err := tunWrite(tunFd, pt); err != nil {
									stats.tunWriteErr.Add(1)
								}
							}
						}
					}
				}
				if !got && pending && st.Load() == nil {
					now = time.Now()
					var ns *session
					if modeV2 {
						if len(rxBuf) >= replyV2MinLen && len(rxBuf) <= replyV2MaxLen && validReplyV2(psk, rxBuf, cr[:]) {
							sr := rxBuf[randSize : 2*randSize]
							if s2, e := newSession(psk, cr[:], sr, false, true); e == nil {
								ns = s2
							}
						}
					} else if rxBuf[0] == msgReply && len(rxBuf) == replyLen && validReply(psk, rxBuf, cr[:]) {
						sr := rxBuf[1+randSize : 1+2*randSize]
						if s2, e := newSession(psk, cr[:], sr, false, false); e == nil {
							ns = s2
						}
					}
					if ns != nil {
						st.Store(ns)
						lastRecv = now
						pktsSinceClock = 0
						pending = false
						tries = 0
						stats.handshakeOK.Add(1)
						rearm(now)
						log.Printf("mtun: session established with server %s", conn.RemoteAddr())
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
				if pending {
					sendRetry(now)
				} else {
					sendFresh(now, true)
				}
			}
		} else if now.Sub(lastRecv) > deadAfter {
			st.Store(nil)
			pending = false
			sendFresh(now, true)
			stats.handshakeFail.Add(1)
			log.Printf("mtun: session timed out, re-handshaking")
		}
		rearm(now)
	}
}

func handleServerPayload(s *session, conn *net.UDPConn, tunFd int, pt []byte) {
	if len(pt) == 0 || (s.v2 && pt[0] == keepaliveMarker) {
		var echo []byte
		if s.v2 && len(pt) > 0 {
			if len(pt) > keepaliveMaxBytes {
				return
			}
			echo = pt
		}
		var kb [headerSize + keepaliveMaxBytes + tagSize]byte
		out := sealData(s, kb[:headerSize], echo)
		stats.keepaliveTx.Add(1)
		if _, err := conn.WriteToUDPAddrPort(out, s.peer); err != nil {
			stats.txErrors.Add(1)
		}
		return
	}
	stats.rxPackets.Add(1)
	if err := tunWrite(tunFd, pt); err != nil {
		stats.tunWriteErr.Add(1)
	}
}

// serverRx handles hello handshakes, inbound data, and keepalive echoes.
// New clients use the v2 padded handshake; legacy v1 clients are still served
// with the same replay/replacement protections.
func serverRx(st *atomic.Pointer[session], conn *net.UDPConn, psk []byte, tunFd int) {
	buf := make([]byte, maxRxPacket)
	cache := newHelloCache()
	limiter := newHandshakeLimiter()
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
		pkt := buf[:n]
		if s := st.Load(); s != nil && s.peer == src {
			if pt, ok := openData(s, pkt); ok {
				handleServerPayload(s, conn, tunFd, pt)
				continue
			}
			// Not data: allow a handshake retry or a fresh re-handshake from
			// the current peer below.
		}
		v2, ok := handshakeKind(pkt)
		if !ok {
			continue
		}
		now := time.Now()
		if !limiter.allow(src.Addr(), now) {
			continue
		}
		if v2 {
			if !validHelloV2(psk, pkt) {
				continue
			}
		} else if !validHello(psk, pkt) {
			continue
		}
		var crKey [randSize]byte
		copy(crKey[:], helloClientRand(pkt, v2))
		reply, status := cache.check(crKey, src, v2, now)
		switch status {
		case helloReplay:
			// A previously completed Hello replayed from another source (or
			// another wire version): drop silently, never replace the session.
			continue
		case helloRetry:
			if cur := st.Load(); cur != nil && cur.peer == src && cur.cr == crKey {
				_, _ = conn.WriteToUDPAddrPort(reply, src)
			}
			continue
		}
		var sr [randSize]byte
		if _, err := rand.Read(sr[:]); err != nil {
			continue
		}
		var (
			ns       *session
			replyPkt []byte
			serr     error
		)
		if v2 {
			ns, serr = newSession(psk, crKey[:], sr[:], true, true)
			if serr != nil {
				continue
			}
			replyPkt = buildReplyV2(psk, crKey[:], sr[:], handshakePadding(handshakePadMin, handshakePadMax))
		} else {
			ns, serr = newSession(psk, crKey[:], sr[:], true, false)
			if serr != nil {
				continue
			}
			replyPkt = buildReply(psk, crKey[:], sr[:])
		}
		ns.peer = src
		st.Store(ns)
		cache.store(crKey, src, v2, replyPkt, now)
		stats.handshakeOK.Add(1)
		_, _ = conn.WriteToUDPAddrPort(replyPkt, src)
		log.Printf("mtun: session established with client %s", src)
	}
}
