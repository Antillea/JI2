package soft

import (
	"crypto/rand"
	"encoding/hex"
	"testing"

	ref "golang.org/x/crypto/poly1305"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPoly1305RFCVector(t *testing.T) {
	key := mustHex(t, "85d6be7857556d337f4452fe42d506a80103808afb0db2fd4abff6af4149f51b")
	msg := []byte("Cryptographic Forum Research Group")
	want := mustHex(t, "a8061dc1305136c6c22b8baf0c0127a9")

	var k [32]byte
	copy(k[:], key)
	var got [16]byte
	Poly1305Sum(&got, msg, &k)
	if string(got[:]) != string(want) {
		t.Fatalf("RFC vector mismatch: got %x want %x", got, want)
	}
}

func TestPoly1305AgainstReference(t *testing.T) {
	lengths := []int{0, 1, 2, 15, 16, 17, 31, 32, 33, 63, 64, 65, 127, 128, 129, 1359, 1360, 1361, 1500, 2048, 4096}
	for _, n := range lengths {
		for trial := 0; trial < 8; trial++ {
			var k [32]byte
			msg := make([]byte, n)
			rand.Read(k[:])
			rand.Read(msg)
			var want, got [16]byte
			ref.Sum(&want, msg, &k)
			Poly1305Sum(&got, msg, &k)
			if got != want {
				t.Fatalf("len=%d trial=%d: got %x want %x", n, trial, got, want)
			}
		}
	}
}

// TestPoly1305EdgeBlocks exercises limb-carry edge cases by comparing against
// the reference implementation on adversarial inputs (all 0xff) and keys.
func TestPoly1305EdgeBlocks(t *testing.T) {
	keys := [][32]byte{
		{},
		[32]byte{31: 0xff},
	}
	for i := range keys {
		for j := range keys[i] {
			keys[i][j] = 0xff
		}
	}
	msgs := [][]byte{
		nil,
		make([]byte, 16),
		func() []byte {
			b := make([]byte, 16)
			for i := range b {
				b[i] = 0xff
			}
			return b
		}(),
		func() []byte {
			b := make([]byte, 100)
			for i := range b {
				b[i] = 0xff
			}
			return b
		}(),
	}
	for ki := range keys {
		for mi, m := range msgs {
			var want, got [16]byte
			ref.Sum(&want, m, &keys[ki])
			Poly1305Sum(&got, m, &keys[ki])
			if got != want {
				t.Fatalf("key=%d msg=%d: got %x want %x", ki, mi, got, want)
			}
		}
	}
}

func BenchmarkPoly1305Sum(b *testing.B) {
	var k [32]byte
	msg := make([]byte, 1376) // 1360-byte payload + 16-byte tag input length
	var out [16]byte
	b.SetBytes(int64(len(msg)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Poly1305Sum(&out, msg, &k)
	}
}

func BenchmarkPoly1305Ref(b *testing.B) {
	var k [32]byte
	msg := make([]byte, 1376)
	var out [16]byte
	b.SetBytes(int64(len(msg)))
	for i := 0; i < b.N; i++ {
		ref.Sum(&out, msg, &k)
	}
}
