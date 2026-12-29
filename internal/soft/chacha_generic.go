//go:build !mipsle

package soft

func chachaBlockFast(x *[16]uint32, out *[16]uint32) { chachaBlock(x, out) }
