//go:build mips || mipsle

package main

import (
	"crypto/cipher"

	"mtun/internal/soft"
)

// newAEAD uses the local soft implementation on MIPS, where the generic
// assembly-less fallback in x/crypto is much slower than our written-for-this
// ChaCha20/Poly1305 code. Wire format is identical to the standard library.
func newAEAD(key []byte) (cipher.AEAD, error) {
	return soft.NewAEAD(key)
}
