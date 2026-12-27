package soft

import (
	"bytes"
	"crypto/rand"
	"testing"

	refaead "golang.org/x/crypto/chacha20poly1305"
	refpoly "golang.org/x/crypto/poly1305"
)

func TestAEADAgainstReference(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	ours, err := NewAEAD(key)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := refaead.New(key)
	if err != nil {
		t.Fatal(err)
	}

	nonce := make([]byte, 12)
	aadLens := []int{0, 1, 15, 16, 17, 33}
	msgLens := []int{0, 1, 2, 15, 16, 17, 31, 32, 63, 64, 65, 127, 128, 1359, 1360, 1361, 1500, 2048}

	for _, al := range aadLens {
		for _, ml := range msgLens {
			rand.Read(nonce)
			aad := make([]byte, al)
			msg := make([]byte, ml)
			rand.Read(aad)
			rand.Read(msg)

			wantCT := ref.Seal(nil, nonce, msg, aad)
			gotCT := ours.Seal(nil, nonce, msg, aad)
			if !bytes.Equal(gotCT, wantCT) {
				t.Fatalf("Seal mismatch aad=%d msg=%d", al, ml)
			}
			wantPT, err := ref.Open(nil, nonce, wantCT, aad)
			if err != nil {
				t.Fatalf("ref Open failed: %v", err)
			}
			gotPT, err := ours.Open(nil, nonce, wantCT, aad)
			if err != nil || !bytes.Equal(gotPT, wantPT) {
				t.Fatalf("Open mismatch aad=%d msg=%d err=%v", al, ml, err)
			}
			// tamper tag / ciphertext / aad all must fail
			bad := append([]byte(nil), wantCT...)
			bad[len(bad)-1] ^= 1
			if _, err := ours.Open(nil, nonce, bad, aad); err == nil {
				t.Fatalf("tampered tag accepted aad=%d msg=%d", al, ml)
			}
			if len(wantCT) > 0 {
				bad = append([]byte(nil), wantCT...)
				bad[0] ^= 1
				if _, err := ours.Open(nil, nonce, bad, aad); err == nil {
					t.Fatalf("tampered ciphertext accepted aad=%d msg=%d", al, ml)
				}
			}
			if al > 0 {
				if _, err := ours.Open(nil, nonce, wantCT, nil); err == nil {
					t.Fatalf("missing aad accepted aad=%d msg=%d", al, ml)
				}
			}
			if ml > 0 {
				if _, err := ours.Open(nil, nonce, wantCT, aad[:0]); err == nil && al == 0 {
					// aad[:0] == nil aad, should still succeed for al==0, so nothing to check
					_ = al
				}
			}
		}
	}
}

func TestAEADInPlace(t *testing.T) {
	key := make([]byte, 32)
	rand.Read(key)
	ours, _ := NewAEAD(key)
	ref, _ := refaead.New(key)
	nonce := make([]byte, 12)
	rand.Read(nonce)

	payload := make([]byte, 1360)
	rand.Read(payload)
	want := ref.Seal(nil, nonce, payload, nil)

	// mimic mtun: header prefix + payload in one buffer, seal in place
	buf := make([]byte, 12+len(payload)+16)
	copy(buf[12:], payload[:])
	nonce2 := append([]byte(nil), nonce...)
	out := ours.Seal(buf[:12], nonce2, buf[12:12+len(payload)], nil)
	if !bytes.Equal(out[12:], want) {
		t.Fatal("in-place seal differs from reference")
	}
	// open in place: prefix buffer with header and ct
	pt, err := ours.Open(out[12:12], nonce2, out[12:], nil)
	if err != nil || !bytes.Equal(pt, payload) {
		t.Fatalf("in-place open failed: %v", err)
	}
	// Open on too-short ciphertext must error, not panic
	if _, err := ours.Open(nil, nonce2, []byte{1, 2, 3}, nil); err == nil {
		t.Fatal("short ciphertext accepted")
	}
}

func TestPoly1305StreamingChunks(t *testing.T) {
	var k [32]byte
	rand.Read(k[:])
	for _, n := range []int{0, 1, 15, 16, 17, 31, 32, 33, 100, 1360} {
		msg := make([]byte, n)
		rand.Read(msg)
		var want, got [16]byte
		refpoly.Sum(&want, msg, &k)
		var p Poly1305
		p.Init(&k)
		// feed in awkward chunk sizes: 1, 3, 7, 16, 19...
		chunks := []int{1, 3, 7, 16, 19, 32}
		i, ci := 0, 0
		for i < len(msg) {
			c := chunks[ci%len(chunks)]
			ci++
			if i+c > len(msg) {
				c = len(msg) - i
			}
			p.Write(msg[i : i+c])
			i += c
		}
		p.Sum(&got)
		if got != want {
			t.Fatalf("len=%d streaming sum mismatch: got %x want %x", n, got, want)
		}
	}
}
