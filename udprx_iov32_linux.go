//go:build linux && (386 || arm || mips || mipsle)

package main

import "golang.org/x/sys/unix"

// setIovLen stores n in Iovec.Len, which is uint32 on 32-bit Linux ABIs.
func setIovLen(iov *unix.Iovec, n int) { iov.Len = uint32(n) }
