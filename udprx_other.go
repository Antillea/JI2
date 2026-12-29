//go:build !linux

package main

import "net"

// udpReader is the portable single-packet fallback used when building outside
// Linux (the batched recvmmsg path lives in udprx_linux.go).
type udpReader struct {
	conn *net.UDPConn
	buf  []byte
	n    int
}

func newUDPReader(conn *net.UDPConn, batch int) *udpReader {
	return &udpReader{conn: conn, buf: make([]byte, maxRxPacket)}
}

func (r *udpReader) ReadBatch() (int, error) {
	n, err := r.conn.Read(r.buf)
	r.n = n
	return n, err
}

func (r *udpReader) Packet(i int) []byte { return r.buf[:r.n] }
