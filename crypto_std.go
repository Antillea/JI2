//go:build !mips && !mipsle

package main

import (
	"crypto/cipher"

	"golang.org/x/crypto/chacha20poly1305"
)

// newAEAD uses x/crypto's ChaCha20-Poly1305 on amd64/arm64 (and other
// non-MIPS targets), where it dispatches to hand-written AVX2/NEON/etc.
// assembly. Wire format is identical to internal/soft.
func newAEAD(key []byte) (cipher.AEAD, error) {
	return chacha20poly1305.New(key)
}
