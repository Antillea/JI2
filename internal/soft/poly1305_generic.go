//go:build !mipsle

package soft

import "unsafe"

const havePolyAsm = false

// poly1305BlocksAsm is never called on non-mipsle builds; the generic path in
// blocks() handles everything.
func poly1305BlocksAsm(hp, rp, sp *uint32, m unsafe.Pointer, blocks int, hibit uint32) {
}
