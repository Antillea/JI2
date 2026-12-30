package main

import (
	"crypto/hmac"
	"crypto/sha256"
)

const (
	msgHello = 0x01
	msgReply = 0x02
	msgData  = 0x03

	randSize   = 16
	macSize    = 16
	keySize    = 32
	headerSize = 12
	tagSize    = 16

	helloLen = 1 + randSize + macSize
	replyLen = 1 + 2*randSize + macSize

	// v2 handshake packets have no fixed type byte and carry random padding:
	//   Hello2: [cr 16][mac 16][padding 32..127]
	//   Reply2: [cr 16][sr 16][mac 16][padding 32..127]
	handshakePadMin = 32
	handshakePadMax = 127
	helloV2BaseLen  = randSize + macSize
	replyV2BaseLen  = 2*randSize + macSize
	helloV2MinLen   = helloV2BaseLen + handshakePadMin
	helloV2MaxLen   = helloV2BaseLen + handshakePadMax
	replyV2MinLen   = replyV2BaseLen + handshakePadMin
	replyV2MaxLen   = replyV2BaseLen + handshakePadMax
)

var (
	labelHello   = []byte("mtun-v1-hello")
	labelReply   = []byte("mtun-v1-reply")
	labelC2S     = []byte("mtun-v1-c2s")
	labelS2C     = []byte("mtun-v1-s2c")
	labelHelloV2 = []byte("mtun-v2-hello")
	labelReplyV2 = []byte("mtun-v2-reply")
	labelC2SV2   = []byte("mtun-v2-c2s")
	labelS2CV2   = []byte("mtun-v2-s2c")
	labelMaskC2S = []byte("mtun-v2-c2s-mask")
	labelMaskS2C = []byte("mtun-v2-s2c-mask")
)

func macSum(psk []byte, parts ...[]byte) []byte {
	m := hmac.New(sha256.New, psk)
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)
}

func buildHello(psk, cr []byte) []byte {
	b := make([]byte, helloLen)
	b[0] = msgHello
	copy(b[1:1+randSize], cr)
	copy(b[1+randSize:], macSum(psk, labelHello, cr)[:macSize])
	return b
}

func validHello(psk, msg []byte) bool {
	if len(msg) != helloLen || msg[0] != msgHello {
		return false
	}
	cr := msg[1 : 1+randSize]
	return hmac.Equal(msg[1+randSize:], macSum(psk, labelHello, cr)[:macSize])
}

func buildReply(psk, cr, sr []byte) []byte {
	b := make([]byte, replyLen)
	b[0] = msgReply
	copy(b[1:1+randSize], cr)
	copy(b[1+randSize:1+2*randSize], sr)
	copy(b[1+2*randSize:], macSum(psk, labelReply, cr, sr)[:macSize])
	return b
}

func validReply(psk, msg, cr []byte) bool {
	if len(msg) != replyLen || msg[0] != msgReply {
		return false
	}
	if !hmac.Equal(msg[1:1+randSize], cr) {
		return false
	}
	sr := msg[1+randSize : 1+2*randSize]
	return hmac.Equal(msg[1+2*randSize:], macSum(psk, labelReply, cr, sr)[:macSize])
}

func deriveKey(psk []byte, label, cr, sr []byte) []byte {
	return macSum(psk, label, cr, sr)[:keySize]
}

func buildHelloV2(psk, cr, pad []byte) []byte {
	b := make([]byte, helloV2BaseLen+len(pad))
	copy(b[:randSize], cr)
	copy(b[helloV2BaseLen:], pad)
	copy(b[randSize:helloV2BaseLen], macSum(psk, labelHelloV2, cr, pad)[:macSize])
	return b
}

func validHelloV2(psk, msg []byte) bool {
	if len(msg) < helloV2MinLen || len(msg) > helloV2MaxLen {
		return false
	}
	cr := msg[:randSize]
	mac := msg[randSize:helloV2BaseLen]
	pad := msg[helloV2BaseLen:]
	return hmac.Equal(mac, macSum(psk, labelHelloV2, cr, pad)[:macSize])
}

func buildReplyV2(psk, cr, sr, pad []byte) []byte {
	b := make([]byte, replyV2BaseLen+len(pad))
	copy(b[:randSize], cr)
	copy(b[randSize:2*randSize], sr)
	copy(b[replyV2BaseLen:], pad)
	copy(b[2*randSize:replyV2BaseLen], macSum(psk, labelReplyV2, cr, sr, pad)[:macSize])
	return b
}

func validReplyV2(psk, msg, cr []byte) bool {
	if len(msg) < replyV2MinLen || len(msg) > replyV2MaxLen {
		return false
	}
	if !hmac.Equal(msg[:randSize], cr) {
		return false
	}
	sr := msg[randSize : 2*randSize]
	mac := msg[2*randSize : replyV2BaseLen]
	pad := msg[replyV2BaseLen:]
	return hmac.Equal(mac, macSum(psk, labelReplyV2, cr, sr, pad)[:macSize])
}

// helloClientRand returns the client random inside a Hello packet for either
// wire version.
func helloClientRand(msg []byte, v2 bool) []byte {
	if v2 {
		return msg[:randSize]
	}
	return msg[1 : 1+randSize]
}

// newSession derives the two direction keys and builds the cipher state.
// server=true means tx=s2c, rx=c2s; server=false means tx=c2s, rx=s2c.
// v2 sessions also derive per-direction header masks for wire obfuscation.
func newSession(psk, cr, sr []byte, server, v2 bool) (*session, error) {
	lc2s, ls2c := labelC2S, labelS2C
	if v2 {
		lc2s, ls2c = labelC2SV2, labelS2CV2
	}
	c2s, err := newAEAD(deriveKey(psk, lc2s, cr, sr))
	if err != nil {
		return nil, err
	}
	s2c, err := newAEAD(deriveKey(psk, ls2c, cr, sr))
	if err != nil {
		return nil, err
	}
	s := &session{v2: v2}
	if server {
		s.tx, s.rx = s2c, c2s
	} else {
		s.tx, s.rx = c2s, s2c
	}
	copy(s.cr[:], cr)
	if v2 {
		var c2sMask, s2cMask [headerSize]byte
		copy(c2sMask[:], macSum(psk, labelMaskC2S, cr, sr)[:headerSize])
		copy(s2cMask[:], macSum(psk, labelMaskS2C, cr, sr)[:headerSize])
		if server {
			s.txMask, s.rxMask = s2cMask, c2sMask
		} else {
			s.txMask, s.rxMask = c2sMask, s2cMask
		}
	}
	return s, nil
}
