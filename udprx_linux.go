//go:build linux

package main

import (
	"net"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// udpReader pulls datagrams from a connected UDP socket. On Linux it uses
// recvmmsg so a burst of packets costs one syscall instead of one per packet;
// the socket's runtime-poller readiness and read deadlines are preserved via
// syscall.RawConn.Read. If the raw fd is unavailable it falls back to Read.
type udpReader struct {
	conn   *net.UDPConn
	raw    syscall.RawConn
	bufs   [][]byte
	iov    []unix.Iovec
	mmsg   []unix.Mmsghdr
	fbuf   []byte
	single int
}

func newUDPReader(conn *net.UDPConn, batch int) *udpReader {
	r := &udpReader{conn: conn}
	if raw, err := conn.SyscallConn(); err == nil {
		r.raw = raw
	}
	if r.raw == nil || batch < 1 {
		r.raw = nil
		return r
	}
	r.bufs = make([][]byte, batch)
	r.iov = make([]unix.Iovec, batch)
	r.mmsg = make([]unix.Mmsghdr, batch)
	for i := range r.bufs {
		b := make([]byte, maxRxPacket)
		r.bufs[i] = b
		// Iovec.Len is uint32 on 32-bit ABIs and uint64 on 64-bit ones.
		r.iov[i].Base = &b[0]
		setIovLen(&r.iov[i], len(b))
		r.mmsg[i].Hdr.Iov = &r.iov[i]
		r.mmsg[i].Hdr.Iovlen = 1
	}
	return r
}

// ReadBatch waits until at least one datagram is available (respecting the
// connection's read deadline) and then drains up to a full batch without
// blocking. Packets are exposed through Packet(i) for 0 <= i < n.
func (r *udpReader) ReadBatch() (int, error) {
	if r.raw == nil {
		if r.fbuf == nil {
			r.fbuf = make([]byte, maxRxPacket)
		}
		n, err := r.conn.Read(r.fbuf)
		r.single = n
		return n, err
	}
	var n int
	var rerr error
	err := r.raw.Read(func(fd uintptr) bool {
		for {
			// The legacy 32-bit recvmmsg ABI takes a fifth timeout argument;
			// passing NULL keeps it non-blocking together with MSG_DONTWAIT.
			r1, _, e := unix.Syscall6(unix.SYS_RECVMMSG, fd,
				uintptr(unsafe.Pointer(&r.mmsg[0])), uintptr(len(r.mmsg)),
				unix.MSG_DONTWAIT, 0, 0)
			if e == unix.EINTR {
				continue
			}
			if e != 0 {
				if e == unix.EAGAIN {
					return false
				}
				rerr = e
				return true
			}
			n = int(r1)
			return true
		}
	})
	if err != nil {
		return 0, err
	}
	if rerr != nil {
		return 0, rerr
	}
	return n, nil
}

// Packet returns the i-th datagram of the last batch.
func (r *udpReader) Packet(i int) []byte {
	if r.raw == nil {
		return r.fbuf[:r.single]
	}
	return r.bufs[i][:r.mmsg[i].Len]
}
