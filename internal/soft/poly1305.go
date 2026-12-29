// Package soft holds pure-Go ChaCha20 / Poly1305 implementations tuned for
// 32-bit targets where the standard library falls back to slow generic code
// (notably linux/mipsle). Correctness is verified against RFC 8439 and against
// golang.org/x/crypto in tests.
package soft

import (
	"encoding/binary"
	"unsafe"
)

const mask26 = 0x3ffffff

func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }

// Poly1305 is a streaming Poly1305 authenticator (RFC 8439) using five
// 26-bit limbs so that 32x32->64 multiplies map directly to MIPS32 multu.
// A Poly1305 value is single-use: Init once, Write any number of times,
// then Sum once.
type Poly1305 struct {
	r0, r1, r2, r3, r4 uint32
	s1, s2, s3, s4     uint32
	h0, h1, h2, h3, h4 uint32
	pad                [4]uint32

	buf    [16]byte
	bufLen int
}

// Init loads the one-time key (r||s).
func (p *Poly1305) Init(key *[32]byte) {
	p.r0 = le32(key[0:]) & mask26
	p.r1 = (le32(key[3:]) >> 2) & 0x3ffff03
	p.r2 = (le32(key[6:]) >> 4) & 0x3ffc0ff
	p.r3 = (le32(key[9:]) >> 6) & 0x3f03fff
	p.r4 = (le32(key[12:]) >> 8) & 0x00fffff
	p.s1, p.s2, p.s3, p.s4 = p.r1*5, p.r2*5, p.r3*5, p.r4*5
	p.pad[0] = le32(key[16:])
	p.pad[1] = le32(key[20:])
	p.pad[2] = le32(key[24:])
	p.pad[3] = le32(key[28:])
	p.h0, p.h1, p.h2, p.h3, p.h4 = 0, 0, 0, 0, 0
	p.bufLen = 0
}

// blocks absorbs m (length a non-zero multiple of 16) with the given hibit.
func (p *Poly1305) blocks(m []byte, hibit uint32) {
	if havePolyAsm && len(m) >= 16 && aligned4(m) {
		// mipsle: run the whole multi-block loop in assembly using MADD
		// (multiply-accumulate into HI:LO), which cuts the 5x5 limb multiply
		// from ~35 to ~14 instructions per accumulator.
		poly1305BlocksAsm(&p.h0, &p.r0, &p.s1, unsafe.Pointer(&m[0]), len(m)/16, hibit)
		return
	}
	h0, h1, h2, h3, h4 := p.h0, p.h1, p.h2, p.h3, p.h4
	r0, r1, r2, r3, r4 := p.r0, p.r1, p.r2, p.r3, p.r4
	s1, s2, s3, s4 := p.s1, p.s2, p.s3, p.s4
	if len(m) >= 16 && aligned4(m) {
		// Fast path: load each 16-byte block as four 32-bit words. Packet
		// buffers are 4-byte aligned (headerSize is 12), so this is the path
		// the tunnel actually takes; binary.LittleEndian would otherwise
		// expand every word into four byte loads on mipsle.
		for len(m) >= 16 {
			p0 := *(*uint32)(unsafe.Pointer(&m[0]))
			p1 := *(*uint32)(unsafe.Pointer(&m[4]))
			p2 := *(*uint32)(unsafe.Pointer(&m[8]))
			p3 := *(*uint32)(unsafe.Pointer(&m[12]))
			h0 += p0 & mask26
			h1 += ((p0 >> 26) | (p1 << 6)) & mask26
			h2 += ((p1 >> 20) | (p2 << 12)) & mask26
			h3 += ((p2 >> 14) | (p3 << 18)) & mask26
			h4 += (p3 >> 8) | hibit

			d0 := uint64(h0)*uint64(r0) + uint64(h1)*uint64(s4) + uint64(h2)*uint64(s3) + uint64(h3)*uint64(s2) + uint64(h4)*uint64(s1)
			d1 := uint64(h0)*uint64(r1) + uint64(h1)*uint64(r0) + uint64(h2)*uint64(s4) + uint64(h3)*uint64(s3) + uint64(h4)*uint64(s2)
			d2 := uint64(h0)*uint64(r2) + uint64(h1)*uint64(r1) + uint64(h2)*uint64(r0) + uint64(h3)*uint64(s4) + uint64(h4)*uint64(s3)
			d3 := uint64(h0)*uint64(r3) + uint64(h1)*uint64(r2) + uint64(h2)*uint64(r1) + uint64(h3)*uint64(r0) + uint64(h4)*uint64(s4)
			d4 := uint64(h0)*uint64(r4) + uint64(h1)*uint64(r3) + uint64(h2)*uint64(r2) + uint64(h3)*uint64(r1) + uint64(h4)*uint64(r0)

			c := d0 >> 26
			h0 = uint32(d0) & mask26
			d1 += c
			c = d1 >> 26
			h1 = uint32(d1) & mask26
			d2 += c
			c = d2 >> 26
			h2 = uint32(d2) & mask26
			d3 += c
			c = d3 >> 26
			h3 = uint32(d3) & mask26
			d4 += c
			c = d4 >> 26
			h4 = uint32(d4) & mask26
			h0 += uint32(c) * 5
			c = uint64(h0 >> 26)
			h0 &= mask26
			h1 += uint32(c)
			m = m[16:]
		}
		p.h0, p.h1, p.h2, p.h3, p.h4 = h0, h1, h2, h3, h4
		return
	}
	for len(m) >= 16 {
		h0 += le32(m[0:]) & mask26
		h1 += (le32(m[3:]) >> 2) & mask26
		h2 += (le32(m[6:]) >> 4) & mask26
		h3 += (le32(m[9:]) >> 6) & mask26
		h4 += (le32(m[12:]) >> 8) | hibit

		d0 := uint64(h0)*uint64(r0) + uint64(h1)*uint64(s4) + uint64(h2)*uint64(s3) + uint64(h3)*uint64(s2) + uint64(h4)*uint64(s1)
		d1 := uint64(h0)*uint64(r1) + uint64(h1)*uint64(r0) + uint64(h2)*uint64(s4) + uint64(h3)*uint64(s3) + uint64(h4)*uint64(s2)
		d2 := uint64(h0)*uint64(r2) + uint64(h1)*uint64(r1) + uint64(h2)*uint64(r0) + uint64(h3)*uint64(s4) + uint64(h4)*uint64(s3)
		d3 := uint64(h0)*uint64(r3) + uint64(h1)*uint64(r2) + uint64(h2)*uint64(r1) + uint64(h3)*uint64(r0) + uint64(h4)*uint64(s4)
		d4 := uint64(h0)*uint64(r4) + uint64(h1)*uint64(r3) + uint64(h2)*uint64(r2) + uint64(h3)*uint64(r1) + uint64(h4)*uint64(r0)

		c := d0 >> 26
		h0 = uint32(d0) & mask26
		d1 += c
		c = d1 >> 26
		h1 = uint32(d1) & mask26
		d2 += c
		c = d2 >> 26
		h2 = uint32(d2) & mask26
		d3 += c
		c = d3 >> 26
		h3 = uint32(d3) & mask26
		d4 += c
		c = d4 >> 26
		h4 = uint32(d4) & mask26
		h0 += uint32(c) * 5
		c = uint64(h0 >> 26)
		h0 &= mask26
		h1 += uint32(c)
		m = m[16:]
	}
	p.h0, p.h1, p.h2, p.h3, p.h4 = h0, h1, h2, h3, h4
}

// Write absorbs data. It never allocates.
func (p *Poly1305) Write(m []byte) {
	if len(m) == 0 {
		return
	}
	if p.bufLen > 0 {
		n := copy(p.buf[p.bufLen:], m)
		p.bufLen += n
		m = m[n:]
		if p.bufLen < 16 {
			return
		}
		p.blocks(p.buf[:], 1<<24)
		p.bufLen = 0
	}
	if len(m) >= 16 {
		full := len(m) &^ 15
		p.blocks(m[:full], 1<<24)
		m = m[full:]
	}
	if len(m) > 0 {
		p.bufLen = copy(p.buf[:], m)
	}
}

// Sum finalizes the MAC into out.
func (p *Poly1305) Sum(out *[16]byte) {
	if p.bufLen > 0 {
		var tail [16]byte
		copy(tail[:], p.buf[:p.bufLen])
		tail[p.bufLen] = 1
		p.blocks(tail[:], 0)
		p.bufLen = 0
	}
	h0, h1, h2, h3, h4 := p.h0, p.h1, p.h2, p.h3, p.h4

	c := h1 >> 26
	h1 &= mask26
	h2 += c
	c = h2 >> 26
	h2 &= mask26
	h3 += c
	c = h3 >> 26
	h3 &= mask26
	h4 += c
	c = h4 >> 26
	h4 &= mask26
	h0 += c * 5
	c = h0 >> 26
	h0 &= mask26
	h1 += c

	// compute h - p (i.e. h + 5 - 2^130) and select it if non-negative
	g0 := h0 + 5
	c = g0 >> 26
	g0 &= mask26
	g1 := h1 + c
	c = g1 >> 26
	g1 &= mask26
	g2 := h2 + c
	c = g2 >> 26
	g2 &= mask26
	g3 := h3 + c
	c = g3 >> 26
	g3 &= mask26
	g4 := h4 + c - (1 << 26)

	mask := (g4 >> 31) - 1
	g0 &= mask
	g1 &= mask
	g2 &= mask
	g3 &= mask
	g4 &= mask
	mask = ^mask
	h0 = (h0 & mask) | g0
	h1 = (h1 & mask) | g1
	h2 = (h2 & mask) | g2
	h3 = (h3 & mask) | g3
	h4 = (h4 & mask) | g4

	// h mod 2^128
	h0 |= h1 << 26
	h1 = (h1 >> 6) | (h2 << 20)
	h2 = (h2 >> 12) | (h3 << 14)
	h3 = (h3 >> 18) | (h4 << 8)

	// mac = (h + s) mod 2^128
	f := uint64(h0) + uint64(p.pad[0])
	h0 = uint32(f)
	f = uint64(h1) + uint64(p.pad[1]) + (f >> 32)
	h1 = uint32(f)
	f = uint64(h2) + uint64(p.pad[2]) + (f >> 32)
	h2 = uint32(f)
	f = uint64(h3) + uint64(p.pad[3]) + (f >> 32)
	h3 = uint32(f)

	putLE(out[0:], h0)
	putLE(out[4:], h1)
	putLE(out[8:], h2)
	putLE(out[12:], h3)
}

// Poly1305Sum computes the Poly1305 tag of msg in one shot.
func Poly1305Sum(out *[16]byte, msg []byte, key *[32]byte) {
	var p Poly1305
	p.Init(key)
	p.Write(msg)
	p.Sum(out)
}
