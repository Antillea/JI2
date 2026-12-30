package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, keySize)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func TestReplayWindowModel(t *testing.T) {
	var w replayWindow
	seen := make(map[uint64]bool)
	var maxSeen uint64
	// deterministic LCG so the test is reproducible without extra imports
	var seed uint64 = 0x9e3779b97f4a7c15
	next := func() uint64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return seed
	}
	for i := 0; i < 300000; i++ {
		var c uint64
		switch next() % 4 {
		case 0: // in-order fresh
			c = maxSeen + 1
		case 1: // small forward jump / reorder
			if maxSeen > 0 {
				d := next() % 400
				if d < maxSeen {
					c = maxSeen - d
				}
			}
		case 2: // big jump
			c = maxSeen + 1 + next()%5000
		case 3: // duplicate of recent
			if maxSeen > 0 {
				d := next() % 64
				if d < maxSeen {
					c = maxSeen - d
				}
			}
		}
		want := false
		if c > 0 {
			if c > w.last {
				want = true
			} else {
				d := w.last - c
				if d < winBits && !seen[c] {
					want = true
				}
			}
		} else {
			// c == 0: pick a fresh in-order value so the loop keeps exercising
			c = maxSeen + 1
			want = true
		}
		got := w.Check(c)
		if got != want {
			t.Fatalf("iter %d ctr=%d last=%d: Check=%v want=%v", i, c, w.last, got, want)
		}
		if got {
			w.Commit(c)
			seen[c] = true
			if c > maxSeen {
				maxSeen = c
			}
		}
	}
}

func TestReplayWindowBasics(t *testing.T) {
	var w replayWindow
	if w.Check(0) {
		t.Fatal("counter 0 must be rejected")
	}
	for c := uint64(1); c <= 5; c++ {
		if !w.Check(c) {
			t.Fatalf("expected fresh %d", c)
		}
		w.Commit(c)
	}
	if w.Check(3) || w.Check(5) {
		t.Fatal("duplicates must be rejected")
	}
	if !w.Check(2) == false {
		t.Fatal("old committed packet must be rejected")
	}
	// jump ahead beyond the window: everything older than last-winBits is dropped
	w.Commit(1)
	w.Commit(5000)
	if w.Check(2000) {
		t.Fatal("too-old counter must be rejected")
	}
	if w.Check(4999) == true {
		// 4999 was never sent and is inside the window, so it is fresh
		w.Commit(4999)
	}
	if w.Check(4999) {
		t.Fatal("duplicate after commit must be rejected")
	}
	if !w.Check(5001) {
		t.Fatal("next counter must be accepted")
	}
}

func TestHandshakeAndFraming(t *testing.T) {
	psk := testKey(t)
	wrong := testKey(t)

	cr := make([]byte, randSize)
	rand.Read(cr)
	hello := buildHello(psk, cr)
	if len(hello) != helloLen || !validHello(psk, hello) {
		t.Fatal("valid hello rejected")
	}
	if validHello(wrong, hello) {
		t.Fatal("hello accepted with wrong key")
	}
	bad := append([]byte(nil), hello...)
	bad[5] ^= 0x40
	if validHello(psk, bad) {
		t.Fatal("tampered hello accepted")
	}

	sr := make([]byte, randSize)
	rand.Read(sr)
	reply := buildReply(psk, cr, sr)
	if len(reply) != replyLen || !validReply(psk, reply, cr) {
		t.Fatal("valid reply rejected")
	}
	otherCR := append([]byte(nil), cr...)
	otherCR[0] ^= 1
	if validReply(psk, reply, otherCR) {
		t.Fatal("reply accepted for wrong client random")
	}
	if validReply(wrong, reply, cr) {
		t.Fatal("reply accepted with wrong key")
	}

	cli, err := newSession(psk, cr, sr, false, false)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newSession(psk, cr, sr, true, false)
	if err != nil {
		t.Fatal(err)
	}

	// client -> server, several packets including empty keepalive, in-place
	var buf [headerSize + 1500 + tagSize]byte
	for i := 0; i < 5; i++ {
		payload := []byte("hello world packet payload")
		if i == 3 {
			payload = nil
		}
		copy(buf[headerSize:], payload)
		out := sealData(cli, buf[:headerSize], buf[headerSize:headerSize+len(payload)])
		if out[0] != msgData {
			t.Fatalf("bad type byte %#x", out[0])
		}
		if ctr := binary.BigEndian.Uint64(out[4:headerSize]); ctr != uint64(i+1) {
			t.Fatalf("counter = %d, want %d", ctr, i+1)
		}
		pkt := append([]byte(nil), out...)
		pt, ok := openData(srv, pkt)
		if !ok {
			t.Fatalf("server failed to open packet %d", i)
		}
		if !bytes.Equal(pt, payload) {
			t.Fatalf("payload mismatch: %q != %q", pt, payload)
		}
		// replay must fail
		if _, ok := openData(srv, pkt); ok {
			t.Fatalf("replayed packet %d accepted", i)
		}
		// tamper must fail and must not poison the window
		tampered := append([]byte(nil), pkt...)
		tampered[len(tampered)-1] ^= 0xff
		if _, ok := openData(srv, tampered); ok {
			t.Fatalf("tampered packet %d accepted", i)
		}
	}

	// server -> client direction is independent
	var b2 [headerSize + 1500 + tagSize]byte
	copy(b2[headerSize:], []byte("reply payload"))
	out := sealData(srv, b2[:headerSize], b2[headerSize:headerSize+13])
	pt, ok := openData(cli, append([]byte(nil), out...))
	if !ok || string(pt) != "reply payload" {
		t.Fatalf("client open failed: ok=%v pt=%q", ok, pt)
	}
	// a packet sealed by the client must not open as if it came from the server
	if _, ok := openData(cli, append([]byte(nil), buf[:headerSize+17+tagSize]...)); ok {
		t.Fatal("reflected ciphertext accepted")
	}
}

func TestOpenDataRejectsGarbage(t *testing.T) {
	psk := testKey(t)
	cr := make([]byte, randSize)
	sr := make([]byte, randSize)
	rand.Read(cr)
	rand.Read(sr)
	s, _ := newSession(psk, cr, sr, true, false)
	if _, ok := openData(s, []byte{msgData}); ok {
		t.Fatal("short packet accepted")
	}
	short := make([]byte, headerSize+tagSize-1)
	short[0] = msgData
	if _, ok := openData(s, short); ok {
		t.Fatal("packet shorter than tag accepted")
	}
	junk := make([]byte, headerSize+tagSize+10)
	junk[0] = msgData
	binary.BigEndian.PutUint64(junk[4:12], 1)
	if _, ok := openData(s, junk); ok {
		t.Fatal("junk packet accepted")
	}
	// window must still be clean: counter 1 from the real sender works
	cli, err := newSession(psk, cr, sr, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var buf [headerSize + 8 + tagSize]byte
	copy(buf[headerSize:], []byte("12345678"))
	out := sealData(cli, buf[:headerSize], buf[headerSize:headerSize+8])
	pt, ok := openData(s, append([]byte(nil), out...))
	if !ok || len(pt) != 8 {
		t.Fatal("garbage poisoned the replay window")
	}
}

func TestHandshakeV2AndFraming(t *testing.T) {
	psk := testKey(t)
	wrong := testKey(t)
	cr := make([]byte, randSize)
	if _, err := rand.Read(cr); err != nil {
		t.Fatal(err)
	}
	hello := buildHelloV2(psk, cr, handshakePadding(handshakePadMin, handshakePadMax))
	if len(hello) < helloV2MinLen || len(hello) > helloV2MaxLen || !validHelloV2(psk, hello) {
		t.Fatalf("valid v2 hello rejected: len=%d", len(hello))
	}
	if validHelloV2(wrong, hello) {
		t.Fatal("v2 hello accepted with wrong key")
	}
	bad := append([]byte(nil), hello...)
	bad[len(bad)-1] ^= 0x40
	if validHelloV2(psk, bad) {
		t.Fatal("tampered v2 hello accepted")
	}
	if validHello(psk, hello) {
		t.Fatal("v2 hello accepted by legacy parser")
	}
	legacy := buildHello(psk, cr)
	if validHelloV2(psk, legacy) {
		t.Fatal("legacy hello accepted by v2 parser")
	}
	if validHelloV2(psk, hello[:helloV2MinLen-1]) {
		t.Fatal("too-short v2 hello accepted")
	}
	tooLong := append(append([]byte(nil), hello...), make([]byte, helloV2MaxLen-len(hello)+1)...)
	if validHelloV2(psk, tooLong) {
		t.Fatal("too-long v2 hello accepted")
	}

	sr := make([]byte, randSize)
	if _, err := rand.Read(sr); err != nil {
		t.Fatal(err)
	}
	reply := buildReplyV2(psk, cr, sr, handshakePadding(handshakePadMin, handshakePadMax))
	if len(reply) < replyV2MinLen || len(reply) > replyV2MaxLen || !validReplyV2(psk, reply, cr) {
		t.Fatalf("valid v2 reply rejected: len=%d", len(reply))
	}
	otherCR := append([]byte(nil), cr...)
	otherCR[0] ^= 1
	if validReplyV2(psk, reply, otherCR) {
		t.Fatal("v2 reply accepted for wrong client random")
	}
	if validReplyV2(wrong, reply, cr) {
		t.Fatal("v2 reply accepted with wrong key")
	}
	rbad := append([]byte(nil), reply...)
	rbad[len(rbad)-1] ^= 0x40
	if validReplyV2(psk, rbad, cr) {
		t.Fatal("tampered v2 reply accepted")
	}

	cli, err := newSession(psk, cr, sr, false, true)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newSession(psk, cr, sr, true, true)
	if err != nil {
		t.Fatal(err)
	}
	legacySrv, err := newSession(psk, cr, sr, true, false)
	if err != nil {
		t.Fatal(err)
	}

	var buf [headerSize + 1500 + tagSize]byte
	for i := 0; i < 5; i++ {
		payload := []byte("hello world packet payload")
		if i == 3 {
			payload = nil
		}
		copy(buf[headerSize:], payload)
		out := sealData(cli, buf[:headerSize], buf[headerSize:headerSize+len(payload)])
		if out[0] == msgData && out[1] == 0 && out[2] == 0 && out[3] == 0 {
			t.Fatal("v2 data header still looks like legacy v1")
		}
		var cb [8]byte
		binary.BigEndian.PutUint64(cb[:], uint64(i+1))
		for j := 0; j < 4; j++ {
			if out[j] != cli.txMask[j]^cb[4+j] {
				t.Fatalf("packet %d v2 header prefix mismatch", i)
			}
		}
		for j := 0; j < 8; j++ {
			if out[4+j] != cli.txMask[4+j]^cb[j] {
				t.Fatalf("packet %d v2 masked counter mismatch", i)
			}
		}
		pkt := append([]byte(nil), out...)
		pt, ok := openData(srv, pkt)
		if !ok || !bytes.Equal(pt, payload) {
			t.Fatalf("v2 open %d failed", i)
		}
		if _, ok := openData(srv, pkt); ok {
			t.Fatalf("v2 replay %d accepted", i)
		}
		tampered := append([]byte(nil), pkt...)
		tampered[0] ^= 0xff
		if _, ok := openData(srv, tampered); ok {
			t.Fatalf("v2 tampered header %d accepted", i)
		}
		if _, ok := openData(legacySrv, append([]byte(nil), pkt...)); ok {
			t.Fatalf("legacy session opened v2 packet %d", i)
		}
	}

	v1cli, err := newSession(psk, cr, sr, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var vb [headerSize + 8 + tagSize]byte
	copy(vb[headerSize:], []byte("12345678"))
	v1pkt := append([]byte(nil), sealData(v1cli, vb[:headerSize], vb[headerSize:headerSize+8])...)
	if _, ok := openData(srv, v1pkt); ok {
		t.Fatal("v2 session opened a v1 packet")
	}
}

func TestHelloCacheAuth(t *testing.T) {
	c := newHelloCache()
	cr := [randSize]byte{1, 2, 3}
	srcA := netip.MustParseAddrPort("192.0.2.1:5000")
	srcB := netip.MustParseAddrPort("192.0.2.2:5000")
	srcOtherPort := netip.MustParseAddrPort("192.0.2.1:5001")
	t0 := time.Unix(1000, 0)

	if _, st := c.check(cr, srcA, true, t0); st != helloFresh {
		t.Fatalf("first hello state = %v, want fresh", st)
	}
	c.store(cr, srcA, true, []byte("reply-v2"), t0)
	rep, st := c.check(cr, srcA, true, t0.Add(time.Second))
	if st != helloRetry || string(rep) != "reply-v2" {
		t.Fatalf("same-source retry = %v %q", st, rep)
	}
	if _, st := c.check(cr, srcB, true, t0.Add(time.Second)); st != helloReplay {
		t.Fatalf("replay from other IP state = %v, want replay", st)
	}
	if _, st := c.check(cr, srcOtherPort, true, t0.Add(time.Second)); st != helloReplay {
		t.Fatalf("replay from other port state = %v, want replay", st)
	}
	if _, st := c.check(cr, srcA, false, t0.Add(time.Second)); st != helloReplay {
		t.Fatalf("cross-version replay state = %v, want replay", st)
	}
	if _, st := c.check(cr, srcA, true, t0.Add(c.ttl+time.Second)); st != helloFresh {
		t.Fatalf("expired hello state = %v, want fresh", st)
	}

	small := &helloCache{m: make(map[[randSize]byte]helloCacheEntry), ttl: time.Minute, max: 2}
	for i := 0; i < 3; i++ {
		key := [randSize]byte{byte(i + 1)}
		small.store(key, srcA, true, []byte{byte(i)}, t0.Add(time.Duration(i)*time.Second))
	}
	if len(small.m) != 2 {
		t.Fatalf("cache size = %d, want 2", len(small.m))
	}
}

func TestHandshakeLimiter(t *testing.T) {
	l := newHandshakeLimiter()
	ipA := netip.MustParseAddr("192.0.2.9")
	ipB := netip.MustParseAddr("192.0.2.10")
	t0 := time.Unix(1000, 0)
	for i := 0; i < int(handshakeBurst); i++ {
		if !l.allow(ipA, t0) {
			t.Fatalf("attempt %d denied within burst", i)
		}
	}
	if l.allow(ipA, t0) {
		t.Fatal("attempt beyond burst allowed")
	}
	if !l.allow(ipB, t0) {
		t.Fatal("other source must have an independent bucket")
	}
	if !l.allow(ipA, t0.Add(time.Second)) {
		t.Fatal("one second refill should allow one more attempt")
	}
	if l.allow(ipA, t0.Add(time.Second)) {
		t.Fatal("refill over-consumed")
	}
}

func TestKeepaliveIntervalJitter(t *testing.T) {
	base := 8 * time.Second
	lo := base * 3 / 4
	hi := base * 5 / 4
	seenDifferent := false
	first := keepaliveInterval(base)
	for i := 0; i < 64; i++ {
		d := keepaliveInterval(base)
		if d < lo || d >= hi {
			t.Fatalf("interval %v outside [%v, %v)", d, lo, hi)
		}
		if d != first {
			seenDifferent = true
		}
	}
	if !seenDifferent {
		t.Fatal("keepalive interval is not randomized")
	}
	if keepaliveInterval(0) != 0 {
		t.Fatal("zero base must stay zero")
	}
}

func startTestServer(t *testing.T, psk []byte) (*net.UDPConn, *atomic.Pointer[session], func()) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	var st atomic.Pointer[session]
	go serverRx(&st, conn, psk, -1)
	return conn, &st, func() { _ = conn.Close() }
}

func dialTestUDP(t *testing.T, srv *net.UDPConn) *net.UDPConn {
	t.Helper()
	c, err := net.DialUDP("udp4", nil, srv.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readUDPTimeout(conn *net.UDPConn, d time.Duration) ([]byte, error) {
	_ = conn.SetReadDeadline(time.Now().Add(d))
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), buf[:n]...), nil
}

func TestServerRejectsHelloReplay(t *testing.T) {
	psk := testKey(t)
	srvConn, st, stop := startTestServer(t, psk)
	defer stop()
	a := dialTestUDP(t, srvConn)
	defer a.Close()
	b := dialTestUDP(t, srvConn)
	defer b.Close()

	cr := make([]byte, randSize)
	if _, err := rand.Read(cr); err != nil {
		t.Fatal(err)
	}
	hello := buildHelloV2(psk, cr, handshakePadding(handshakePadMin, handshakePadMax))
	if _, err := a.Write(hello); err != nil {
		t.Fatal(err)
	}
	reply, err := readUDPTimeout(a, time.Second)
	if err != nil {
		t.Fatalf("v2 handshake reply: %v", err)
	}
	if len(reply) < replyV2MinLen || len(reply) > replyV2MaxLen || !validReplyV2(psk, reply, cr) {
		t.Fatalf("invalid v2 reply (len=%d)", len(reply))
	}
	s1 := st.Load()
	if s1 == nil || !s1.v2 {
		t.Fatalf("expected v2 session, got %+v", s1)
	}
	if s1.peer.Port() != uint16(a.LocalAddr().(*net.UDPAddr).Port) {
		t.Fatalf("session peer %v != client %v", s1.peer, a.LocalAddr())
	}

	// Replaying the captured Hello from another source must be silent and
	// must not replace the active session.
	if _, err := b.Write(hello); err != nil {
		t.Fatal(err)
	}
	if got, err := readUDPTimeout(b, 200*time.Millisecond); err == nil {
		t.Fatalf("replayed v2 hello got reply: %x", got)
	}
	if st.Load() != s1 {
		t.Fatal("replayed v2 hello replaced the active session")
	}

	// Retransmit from the original source reuses the exact cached reply.
	if _, err := a.Write(hello); err != nil {
		t.Fatal(err)
	}
	retry, err := readUDPTimeout(a, time.Second)
	if err != nil {
		t.Fatalf("v2 handshake retransmit: %v", err)
	}
	if !bytes.Equal(retry, reply) {
		t.Fatal("v2 retransmit did not reuse the cached reply")
	}
	if st.Load() != s1 {
		t.Fatal("v2 retransmit replaced the active session")
	}

	// Padded v2 keepalive is echoed (decrypted) without touching the TUN.
	cli, err := newSession(psk, cr, reply[randSize:2*randSize], false, true)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte{keepaliveMarker, 9, 8, 7, 6, 5}
	var kb [headerSize + keepaliveMaxBytes + tagSize]byte
	copy(kb[headerSize:], payload)
	out := sealData(cli, kb[:headerSize], kb[headerSize:headerSize+len(payload)])
	if _, err := a.Write(out); err != nil {
		t.Fatal(err)
	}
	echo, err := readUDPTimeout(a, time.Second)
	if err != nil {
		t.Fatalf("keepalive echo: %v", err)
	}
	pt, ok := openData(cli, echo)
	if !ok || !bytes.Equal(pt, payload) {
		t.Fatalf("keepalive echo mismatch: ok=%v pt=%x", ok, pt)
	}

	// Legacy v1 clients are still accepted, with the same replay protection.
	a2 := dialTestUDP(t, srvConn)
	defer a2.Close()
	b2 := dialTestUDP(t, srvConn)
	defer b2.Close()
	cr2 := make([]byte, randSize)
	if _, err := rand.Read(cr2); err != nil {
		t.Fatal(err)
	}
	lhello := buildHello(psk, cr2)
	if _, err := a2.Write(lhello); err != nil {
		t.Fatal(err)
	}
	lreply, err := readUDPTimeout(a2, time.Second)
	if err != nil {
		t.Fatalf("legacy handshake reply: %v", err)
	}
	if len(lreply) != replyLen || !validReply(psk, lreply, cr2) {
		t.Fatalf("invalid legacy reply (len=%d)", len(lreply))
	}
	s2 := st.Load()
	if s2 == nil || s2.v2 {
		t.Fatalf("expected legacy session, got %+v", s2)
	}
	if _, err := b2.Write(lhello); err != nil {
		t.Fatal(err)
	}
	if got, err := readUDPTimeout(b2, 200*time.Millisecond); err == nil {
		t.Fatalf("replayed legacy hello got reply: %x", got)
	}
	if st.Load() != s2 {
		t.Fatal("replayed legacy hello replaced the active session")
	}
	if _, err := a2.Write(lhello); err != nil {
		t.Fatal(err)
	}
	lretry, err := readUDPTimeout(a2, time.Second)
	if err != nil {
		t.Fatalf("legacy handshake retransmit: %v", err)
	}
	if !bytes.Equal(lretry, lreply) {
		t.Fatal("legacy retransmit did not reuse the cached reply")
	}
}

func fakeHandshakeServer(conn *net.UDPConn, psk []byte, supportV2 bool) {
	buf := make([]byte, 2048)
	for {
		n, src, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		pkt := buf[:n]
		if supportV2 && validHelloV2(psk, pkt) {
			cr := append([]byte(nil), helloClientRand(pkt, true)...)
			var sr [randSize]byte
			if _, err := rand.Read(sr[:]); err != nil {
				return
			}
			reply := buildReplyV2(psk, cr, sr[:], handshakePadding(handshakePadMin, handshakePadMax))
			_, _ = conn.WriteToUDPAddrPort(reply, src)
			return
		}
		if len(pkt) == helloLen && pkt[0] == msgHello && validHello(psk, pkt) {
			cr := append([]byte(nil), helloClientRand(pkt, false)...)
			var sr [randSize]byte
			if _, err := rand.Read(sr[:]); err != nil {
				return
			}
			_, _ = conn.WriteToUDPAddrPort(buildReply(psk, cr, sr[:]), src)
			return
		}
	}
}

func waitTestSession(t *testing.T, st *atomic.Pointer[session], d time.Duration) *session {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		if s := st.Load(); s != nil {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatal("session was not established in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestClientPrefersV2AndFallsBackLegacy(t *testing.T) {
	psk := testKey(t)
	t.Run("v2", func(t *testing.T) {
		srv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Close()
		go fakeHandshakeServer(srv, psk, true)
		cli, err := net.DialUDP("udp4", nil, srv.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		defer cli.Close()
		var st atomic.Pointer[session]
		go clientRx(&st, cli, psk, -1, 8*time.Second)
		if s := waitTestSession(t, &st, 2*time.Second); !s.v2 {
			t.Fatal("client did not negotiate v2")
		}
	})
	t.Run("legacy-fallback", func(t *testing.T) {
		srv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Close()
		go fakeHandshakeServer(srv, psk, false)
		cli, err := net.DialUDP("udp4", nil, srv.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		defer cli.Close()
		var st atomic.Pointer[session]
		start := time.Now()
		go clientRx(&st, cli, psk, -1, 8*time.Second)
		s := waitTestSession(t, &st, 4*time.Second)
		if s.v2 {
			t.Fatal("fallback session must use legacy v1 framing")
		}
		if time.Since(start) > 4*time.Second {
			t.Fatalf("fallback took too long: %v", time.Since(start))
		}
	})
}

func benchmarkSealOpen(b *testing.B, v2 bool) {
	psk := make([]byte, keySize)
	cr := make([]byte, randSize)
	sr := make([]byte, randSize)
	rand.Read(psk)
	rand.Read(cr)
	rand.Read(sr)
	cli, _ := newSession(psk, cr, sr, false, v2)
	srv, _ := newSession(psk, cr, sr, true, v2)
	const size = 1360
	buf := make([]byte, headerSize+size+tagSize)
	payload := buf[headerSize : headerSize+size]
	rand.Read(payload)
	b.SetBytes(size)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := sealData(cli, buf[:headerSize], payload)
		pt, ok := openData(srv, out)
		if !ok || len(pt) != size {
			b.Fatal("roundtrip failed")
		}
	}
}

func BenchmarkSealOpen(b *testing.B) {
	benchmarkSealOpen(b, false)
}

func BenchmarkSealOpenV2(b *testing.B) {
	benchmarkSealOpen(b, true)
}
