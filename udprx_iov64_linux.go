//go:build linux && !(386 || arm || mips || mipsle)

package main

import "golang.org/x/sys/unix"

// setIovLen stores n in Iovec.Len, which is uint64 on 64-bit Linux ABIs.
func setIovLen(iov *unix.Iovec, n int) { iov.Len = uint64(n) }
