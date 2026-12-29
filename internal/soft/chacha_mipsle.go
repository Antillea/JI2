//go:build mipsle

package soft

// chachaBlockFast is implemented in chacha_mipsle.s and is bit-identical to
// chachaBlock.
func chachaBlockFast(x *[16]uint32, out *[16]uint32)
