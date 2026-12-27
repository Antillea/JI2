// Command cryptobench measures raw crypto throughput on the target device.
// Not part of the mtun binary; build it for mipsle and run on the router.
package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/bits"
	"time"

	"golang.org/x/crypto/chacha20"
	"golang.org/x/crypto/chacha20poly1305"
)

const size = 1360

func putLE(b []byte, v uint32) { binary.LittleEndian.PutUint32(b, v) }

func run(name string, n int, bytesPerOp int, f func()) {
	start := time.Now()
	for i := 0; i < n; i++ {
		f()
	}
	d := time.Since(start)
	mbps := float64(n*bytesPerOp) / d.Seconds() / 1e6
	fmt.Printf("%-30s %8.1f us/op  %7.2f MB/s\n", name, float64(d.Microseconds())/float64(n), mbps)
}

// chachaXorSoft streams keystream over src into dst with our unrolled block.
func chachaXorSoft(dst, src []byte, key *[8]uint32, nonce *[3]uint32, counter uint32, rounds int) {
	var x [16]uint32
	var block [64]byte
	x[0], x[1], x[2], x[3] = 0x61707865, 0x3320646e, 0x79622d32, 0x6b206574
	copy(x[4:12], key[:])
	x[13], x[14], x[15] = nonce[0], nonce[1], nonce[2]
	for len(src) >= 64 {
		x[12] = counter
		counter++
		chachaBlockSoft(&x, &block, rounds)
		for i := 0; i < 64; i += 4 {
			v := binary.LittleEndian.Uint32(src[i:]) ^ binary.LittleEndian.Uint32(block[i:])
			putLE(dst[i:], v)
		}
		dst = dst[64:]
		src = src[64:]
	}
	if len(src) > 0 {
		x[12] = counter
		chachaBlockSoft(&x, &block, rounds)
		for i := range src {
			dst[i] = src[i] ^ block[i]
		}
	}
}

func main() {
	key := make([]byte, 32)
	nonce := make([]byte, 12)
	plain := make([]byte, size)
	for i := range plain {
		plain[i] = byte(i)
	}
	ct := make([]byte, size)
	sealed := make([]byte, 0, size+64)
	out := make([]byte, 0, size+64)

	const n = 400

	// --- reference: x/crypto chacha20poly1305 (no asm on mips) ---
	cc, _ := chacha20poly1305.New(key)
	sealed = cc.Seal(sealed[:0], nonce, plain, nil)
	run("x/crypto chacha20poly1305 seal", n, size, func() {
		out = cc.Seal(out[:0], nonce, plain, nil)
	})
	run("x/crypto chacha20poly1305 open", n, size, func() {
		_, _ = cc.Open(ct[:0], nonce, sealed, nil)
	})
	ac, _ := chacha20.NewUnauthenticatedCipher(key, nonce)
	run("x/crypto chacha20 xor", n, size, func() {
		ac.XORKeyStream(ct, plain)
	})

	// --- our unrolled pure-Go chacha20, 20/12/8 rounds ---
	var kw [8]uint32
	for i := 0; i < 8; i++ {
		kw[i] = binary.LittleEndian.Uint32(key[i*4:])
	}
	var nw [3]uint32
	for i := 0; i < 3; i++ {
		nw[i] = binary.LittleEndian.Uint32(nonce[i*4:])
	}
	for _, r := range []int{20, 12, 8} {
		rr := r
		run(fmt.Sprintf("soft chacha20 r%d xor", rr), n, size, func() {
			chachaXorSoft(ct, plain, &kw, &nw, 1, rr)
		})
	}
	run("soft2 chacha20 r20 xor", n, size, func() {
		chachaXorSoft2(ct, plain, &kw, &nw, 1, 20)
	})
	run("soft2 chacha20 r12 xor", n, size, func() {
		chachaXorSoft2(ct, plain, &kw, &nw, 1, 12)
	})

	// --- stdlib AES (pure Go on mips), pure Go sha256/hmac ---
	blk, _ := aes.NewCipher(key[:16])
	gcm, _ := cipher.NewGCM(blk)
	run("aes128-gcm seal", n, size, func() {
		out = gcm.Seal(out[:0], nonce, plain, nil)
	})
	iv := make([]byte, 16)
	ctr := cipher.NewCTR(blk, iv)
	run("aes128-ctr", n, size, func() {
		ctr.XORKeyStream(ct, plain)
	})
	run("sha256", n, size, func() {
		_ = sha256.Sum256(plain)
	})
	mac := hmac.New(sha256.New, key)
	dst := make([]byte, 0, 32)
	run("hmac-sha256", n, size, func() {
		mac.Reset()
		mac.Write(plain)
		dst = mac.Sum(dst[:0])
	})
	_ = dst
	_ = bits.RotateLeft32
}
