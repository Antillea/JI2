package soft

import (
	"crypto/rand"
	"encoding/binary"
	"testing"

	"golang.org/x/crypto/chacha20"
)

// TestChachaBlockFastMatchesReference checks the block function (assembly on
// mipsle) against the x/crypto ChaCha20 implementation for a range of keys,
// nonces and counters.
func TestChachaBlockFastMatchesReference(t *testing.T) {
	var key [32]byte
	var nonce [12]byte
	for trial := 0; trial < 16; trial++ {
		rand.Read(key[:])
		rand.Read(nonce[:])
		ctr := uint32(trial * 12345)
		var x [16]uint32
		x[0], x[1], x[2], x[3] = 0x61707865, 0x3320646e, 0x79622d32, 0x6b206574
		for i := 0; i < 8; i++ {
			x[4+i] = binary.LittleEndian.Uint32(key[4*i:])
		}
		x[12] = ctr
		x[13] = binary.LittleEndian.Uint32(nonce[0:])
		x[14] = binary.LittleEndian.Uint32(nonce[4:])
		x[15] = binary.LittleEndian.Uint32(nonce[8:])

		var gotPure, gotFast [16]uint32
		chachaBlock(&x, &gotPure)
		chachaBlockFast(&x, &gotFast)
		if gotPure != gotFast {
			t.Fatalf("trial %d: fast block differs from pure Go\npure=%x\nfast=%x", trial, gotPure, gotFast)
		}

		c, err := chacha20.NewUnauthenticatedCipher(key[:], nonce[:])
		if err != nil {
			t.Fatal(err)
		}
		c.SetCounter(ctr)
		want := make([]byte, 64)
		c.XORKeyStream(want, make([]byte, 64))
		for i, w := range gotFast {
			if g := binary.LittleEndian.Uint32(want[4*i:]); g != w {
				t.Fatalf("trial %d word %d: got %08x want %08x", trial, i, w, g)
			}
		}
	}
}
