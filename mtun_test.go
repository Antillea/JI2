package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"testing"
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

	cli, err := newSession(psk, cr, sr, false)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newSession(psk, cr, sr, true)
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
	s, _ := newSession(psk, cr, sr, true)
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
	cli, err := newSession(psk, cr, sr, false)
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

func BenchmarkSealOpen(b *testing.B) {
	psk := make([]byte, keySize)
	cr := make([]byte, randSize)
	sr := make([]byte, randSize)
	rand.Read(psk)
	rand.Read(cr)
	rand.Read(sr)
	cli, _ := newSession(psk, cr, sr, false)
	srv, _ := newSession(psk, cr, sr, true)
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
