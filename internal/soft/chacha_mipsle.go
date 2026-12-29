//go:build mipsle

package soft

import "unsafe"

// chachaBlockFast is implemented in chacha_mipsle.s and is bit-identical to
// chachaBlock.
//
//go:noescape
func chachaBlockFast(x *[16]uint32, out *[16]uint32)

// chachaXORBlocks XORs blocks*64 bytes of src with the ChaCha20 keystream
// (starting at counter x[12]) into dst. It is implemented in chacha_mipsle.s
// and advances x[12] by blocks.
//
//go:noescape
func chachaXORBlocks(x *[16]uint32, dst, src unsafe.Pointer, blocks int)
