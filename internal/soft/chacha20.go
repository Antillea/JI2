package soft

import (
	"encoding/binary"
	"math/bits"
)

func putLE(b []byte, v uint32) { binary.LittleEndian.PutUint32(b, v) }

// chachaBlock runs the 20-round ChaCha20 block function on the state x
// and writes the 64-byte output to out. The state layout is x[12]=block
// counter, x[13..15]=nonce words.
func chachaBlock(x *[16]uint32, out *[64]byte) {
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
	putLE(out[0:], x0+x[0])
	putLE(out[4:], x1+x[1])
	putLE(out[8:], x2+x[2])
	putLE(out[12:], x3+x[3])
	putLE(out[16:], x4+x[4])
	putLE(out[20:], x5+x[5])
	putLE(out[24:], x6+x[6])
	putLE(out[28:], x7+x[7])
	putLE(out[32:], x8+x[8])
	putLE(out[36:], x9+x[9])
	putLE(out[40:], x10+x[10])
	putLE(out[44:], x11+x[11])
	putLE(out[48:], x12+x[12])
	putLE(out[52:], x13+x[13])
	putLE(out[56:], x14+x[14])
	putLE(out[60:], x15+x[15])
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

// chachaBlockAt computes one keystream block for the given counter.
func chachaBlockAt(key *[32]byte, nonce []byte, counter uint32, out *[64]byte) {
	x := chachaSetup(key, nonce)
	x[12] = counter
	chachaBlock(&x, out)
}

// chachaXOR XORs src with keystream starting at block counter into dst.
// dst and src may overlap exactly (in-place).
func chachaXOR(dst, src []byte, key *[32]byte, nonce []byte, counter uint32) {
	x := chachaSetup(key, nonce)
	var block [64]byte
	for len(src) >= 64 {
		x[12] = counter
		counter++
		chachaBlock(&x, &block)
		for i := 0; i < 64; i += 4 {
			putLE(dst[i:], binary.LittleEndian.Uint32(src[i:])^binary.LittleEndian.Uint32(block[i:]))
		}
		dst = dst[64:]
		src = src[64:]
	}
	if len(src) > 0 {
		x[12] = counter
		chachaBlock(&x, &block)
		for i := range src {
			dst[i] = src[i] ^ block[i]
		}
	}
}
