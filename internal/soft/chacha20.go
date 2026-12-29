package soft

import (
	"encoding/binary"
	"math/bits"
	"unsafe"
)

func putLE(b []byte, v uint32) { binary.LittleEndian.PutUint32(b, v) }

func aligned4(b []byte) bool {
	return len(b) > 0 && uintptr(unsafe.Pointer(&b[0]))&3 == 0
}

// chachaBlock runs the 20-round ChaCha20 block function on the state x
// and writes the 16 keystream words to out. The state layout is
// x[12]=block counter, x[13..15]=nonce words.
func chachaBlock(x *[16]uint32, out *[16]uint32) {
	x0 := x[0]
	x1 := x[1]
	x2 := x[2]
	x3 := x[3]
	x4 := x[4]
	x5 := x[5]
	x6 := x[6]
	x7 := x[7]
	x8 := x[8]
	x9 := x[9]
	x10 := x[10]
	x11 := x[11]
	x12 := x[12]
	x13 := x[13]
	x14 := x[14]
	x15 := x[15]
	for i := 0; i < 10; i++ {
		x0 += x4
		x12 = bits.RotateLeft32(x12^x0, 16)
		x8 += x12
		x4 = bits.RotateLeft32(x4^x8, 12)
		x0 += x4
		x12 = bits.RotateLeft32(x12^x0, 8)
		x8 += x12
		x4 = bits.RotateLeft32(x4^x8, 7)
		x1 += x5
		x13 = bits.RotateLeft32(x13^x1, 16)
		x9 += x13
		x5 = bits.RotateLeft32(x5^x9, 12)
		x1 += x5
		x13 = bits.RotateLeft32(x13^x1, 8)
		x9 += x13
		x5 = bits.RotateLeft32(x5^x9, 7)
		x2 += x6
		x14 = bits.RotateLeft32(x14^x2, 16)
		x10 += x14
		x6 = bits.RotateLeft32(x6^x10, 12)
		x2 += x6
		x14 = bits.RotateLeft32(x14^x2, 8)
		x10 += x14
		x6 = bits.RotateLeft32(x6^x10, 7)
		x3 += x7
		x15 = bits.RotateLeft32(x15^x3, 16)
		x11 += x15
		x7 = bits.RotateLeft32(x7^x11, 12)
		x3 += x7
		x15 = bits.RotateLeft32(x15^x3, 8)
		x11 += x15
		x7 = bits.RotateLeft32(x7^x11, 7)
		x0 += x5
		x15 = bits.RotateLeft32(x15^x0, 16)
		x10 += x15
		x5 = bits.RotateLeft32(x5^x10, 12)
		x0 += x5
		x15 = bits.RotateLeft32(x15^x0, 8)
		x10 += x15
		x5 = bits.RotateLeft32(x5^x10, 7)
		x1 += x6
		x12 = bits.RotateLeft32(x12^x1, 16)
		x11 += x12
		x6 = bits.RotateLeft32(x6^x11, 12)
		x1 += x6
		x12 = bits.RotateLeft32(x12^x1, 8)
		x11 += x12
		x6 = bits.RotateLeft32(x6^x11, 7)
		x2 += x7
		x13 = bits.RotateLeft32(x13^x2, 16)
		x8 += x13
		x7 = bits.RotateLeft32(x7^x8, 12)
		x2 += x7
		x13 = bits.RotateLeft32(x13^x2, 8)
		x8 += x13
		x7 = bits.RotateLeft32(x7^x8, 7)
		x3 += x4
		x14 = bits.RotateLeft32(x14^x3, 16)
		x9 += x14
		x4 = bits.RotateLeft32(x4^x9, 12)
		x3 += x4
		x14 = bits.RotateLeft32(x14^x3, 8)
		x9 += x14
		x4 = bits.RotateLeft32(x4^x9, 7)
	}
	out[0] = x0 + x[0]
	out[1] = x1 + x[1]
	out[2] = x2 + x[2]
	out[3] = x3 + x[3]
	out[4] = x4 + x[4]
	out[5] = x5 + x[5]
	out[6] = x6 + x[6]
	out[7] = x7 + x[7]
	out[8] = x8 + x[8]
	out[9] = x9 + x[9]
	out[10] = x10 + x[10]
	out[11] = x11 + x[11]
	out[12] = x12 + x[12]
	out[13] = x13 + x[13]
	out[14] = x14 + x[14]
	out[15] = x15 + x[15]
}

func chachaSetup(key *[32]byte, nonce []byte) [16]uint32 {
	var x [16]uint32
	x[0], x[1], x[2], x[3] = 0x61707865, 0x3320646e, 0x79622d32, 0x6b206574
	for i := 0; i < 8; i++ {
		x[4+i] = binary.LittleEndian.Uint32(key[4*i:])
	}
	x[13] = binary.LittleEndian.Uint32(nonce[0:])
	x[14] = binary.LittleEndian.Uint32(nonce[4:])
	x[15] = binary.LittleEndian.Uint32(nonce[8:])
	return x
}

// chachaBlockAt computes one keystream block (16 words) for the given counter.
func chachaBlockAt(key *[32]byte, nonce []byte, counter uint32, out *[16]uint32) {
	x := chachaSetup(key, nonce)
	x[12] = counter
	chachaBlockFast(&x, out)
}

// chachaXOR XORs src with the keystream starting at block counter into dst.
// dst and src may overlap exactly (in-place). The common aligned case works on
// 32-bit words directly: encoding/binary on mipsle expands every Uint32 into
// four byte loads/stores, which dominates the cipher's cost on that target.
func chachaXOR(dst, src []byte, key *[32]byte, nonce []byte, counter uint32) {
	x := chachaSetup(key, nonce)
	var ks [16]uint32
	full := len(src) &^ 63
	off := 0
	if full > 0 && aligned4(dst) && aligned4(src) {
		// Aligned fast path: one fused asm loop generates the keystream and
		// XORs it into dst word by word, avoiding the intermediate keystream
		// buffer and the per-word Go loop.
		x[12] = counter
		blocks := full / 64
		chachaXORBlocks(&x, unsafe.Pointer(&dst[0]), unsafe.Pointer(&src[0]), blocks)
		counter += uint32(blocks)
		off = full
	} else {
		for off < full {
			x[12] = counter
			counter++
			chachaBlockFast(&x, &ks)
			for i := 0; i < 16; i++ {
				putLE(dst[off+4*i:], binary.LittleEndian.Uint32(src[off+4*i:])^ks[i])
			}
			off += 64
		}
	}
	if off < len(src) {
		x[12] = counter
		chachaBlockFast(&x, &ks)
		j := 0
		for i := off; i < len(src); i++ {
			w := ks[j>>2]
			dst[i] = src[i] ^ byte(w>>(8*uint(j&3)))
			j++
		}
	}
}
