package main

import (
	"crypto/hmac"
	"crypto/sha256"

	"mtun/internal/soft"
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
)

var (
	labelHello = []byte("mtun-v1-hello")
	labelReply = []byte("mtun-v1-reply")
	labelC2S   = []byte("mtun-v1-c2s")
	labelS2C   = []byte("mtun-v1-s2c")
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

// newSession derives the two direction keys and builds the cipher state.
// server=true means tx=s2c, rx=c2s; server=false means tx=c2s, rx=s2c.
func newSession(psk, cr, sr []byte, server bool) (*session, error) {
	c2s, err := soft.NewAEAD(deriveKey(psk, labelC2S, cr, sr))
	if err != nil {
		return nil, err
	}
	s2c, err := soft.NewAEAD(deriveKey(psk, labelS2C, cr, sr))
	if err != nil {
		return nil, err
	}
	s := &session{}
	if server {
		s.tx, s.rx = s2c, c2s
	} else {
		s.tx, s.rx = c2s, s2c
	}
	return s, nil
}
