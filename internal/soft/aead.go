package soft

import (
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

const (
	KeySize   = 32
	NonceSize = 12
	TagSize   = 16
)

var (
	errOpen = errors.New("chacha20poly1305: message authentication failed")
	zeroes  [16]byte
)

type aead struct {
	key [32]byte
}

// NewAEAD returns a ChaCha20-Poly1305 AEAD (RFC 8439) built on the soft
// ChaCha20 and Poly1305 primitives. Drop-in compatible with
// golang.org/x/crypto/chacha20poly1305.New for 32-byte keys.
func NewAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, errors.New("soft: chacha20poly1305 bad key length")
	}
	a := &aead{}
	copy(a.key[:], key)
	return a, nil
}

func (a *aead) NonceSize() int { return NonceSize }
func (a *aead) Overhead() int  { return TagSize }

func sliceForAppend(in []byte, n int) (head, tail []byte) {
	if total := len(in) + n; cap(in) >= total {
		head = in[:total]
	} else {
		head = make([]byte, total)
		copy(head, in)
	}
	tail = head[len(in):]
	return
}

// tag computes the Poly1305 tag over the RFC 8439 MAC input.
func (a *aead) tag(out *[16]byte, nonce, ct, aad []byte) {
	var ks [16]uint32
	chachaBlockAt(&a.key, nonce, 0, &ks)
	var polyKey [32]byte
	for i := 0; i < 8; i++ {
		putLE(polyKey[4*i:], ks[i])
	}

	var p Poly1305
	p.Init(&polyKey)
	if len(aad) > 0 {
		p.Write(aad)
		if r := len(aad) & 15; r != 0 {
			p.Write(zeroes[:16-r])
		}
	}
	p.Write(ct)
	if r := len(ct) & 15; r != 0 {
		p.Write(zeroes[:16-r])
	}
	var lens [16]byte
	binary.LittleEndian.PutUint64(lens[0:], uint64(len(aad)))
	binary.LittleEndian.PutUint64(lens[8:], uint64(len(ct)))
	p.Write(lens[:])
	p.Sum(out)
}

func (a *aead) Seal(dst, nonce, plaintext, additionalData []byte) []byte {
	if len(nonce) != NonceSize {
		panic("soft: bad nonce length passed to Seal")
	}
	ret, out := sliceForAppend(dst, len(plaintext)+TagSize)
	ct := out[:len(plaintext)]
	chachaXOR(ct, plaintext, &a.key, nonce, 1)
	var t [16]byte
	a.tag(&t, nonce, ct, additionalData)
	copy(out[len(plaintext):], t[:])
	return ret
}

func (a *aead) Open(dst, nonce, ciphertext, additionalData []byte) ([]byte, error) {
	if len(nonce) != NonceSize {
		panic("soft: bad nonce length passed to Open")
	}
	if len(ciphertext) < TagSize {
		return nil, errOpen
	}
	ct := ciphertext[:len(ciphertext)-TagSize]
	tag := ciphertext[len(ciphertext)-TagSize:]
	var t [16]byte
	a.tag(&t, nonce, ct, additionalData)
	if subtle.ConstantTimeCompare(t[:], tag) != 1 {
		return nil, errOpen
	}
	ret, out := sliceForAppend(dst, len(ct))
	chachaXOR(out, ct, &a.key, nonce, 1)
	return ret, nil
}
