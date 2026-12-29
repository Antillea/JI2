//go:build !mipsle

package soft

import "unsafe"

func chachaBlockFast(x *[16]uint32, out *[16]uint32) { chachaBlock(x, out) }

// chachaXORBlocks is the portable fallback for chacha_mipsle.s: one keystream
// block at a time, XORed word-wise. It advances x[12] by blocks.
func chachaXORBlocks(x *[16]uint32, dst, src unsafe.Pointer, blocks int) {
	var ks [16]uint32
	for b := 0; b < blocks; b++ {
		chachaBlockFast(x, &ks)
		for i := 0; i < 16; i++ {
			dp := (*uint32)(unsafe.Add(dst, 4*i))
			sp := (*uint32)(unsafe.Add(src, 4*i))
			*dp = *sp ^ ks[i]
		}
		dst = unsafe.Add(dst, 64)
		src = unsafe.Add(src, 64)
		x[12]++
	}
}
