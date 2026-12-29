//go:build mipsle

package soft

import "unsafe"

const havePolyAsm = true

// poly1305BlocksAsm is implemented in poly1305_mipsle.s. hp points to the five
// uint32 h limbs; rp/sp point to r0..r4 and s1..s4 respectively.
//
//go:noescape
func poly1305BlocksAsm(hp, rp, sp *uint32, m unsafe.Pointer, blocks int, hibit uint32)
