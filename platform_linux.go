//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ---- TUN device ----------------------------------------------------------

// ifreq is sized for the largest Linux layout (40 bytes on 64-bit); the
// kernel reads only sizeof(struct ifreq) for the running arch, so a larger
// buffer is always safe for both 32-bit MIPS and 64-bit hosts.
type ifreqBuf [40]byte

func newIfreq(name string) *ifreqBuf {
	var b ifreqBuf
	copy(b[:unix.IFNAMSIZ-1], name)
	return &b
}

func ioctl(fd int, req uintptr, b *ifreqBuf) error {
	_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(b)))
	if e != 0 {
		return e
	}
	return nil
}

// openTun creates (or attaches to) a TUN device with the given name, sets its
// MTU, optional IPv4 address/prefix and brings it up.
func openTun(name string, mtu int, addr string) (int, error) {
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open /dev/net/tun: %w", err)
	}
	ifr := newIfreq(name)
	binary.LittleEndian.PutUint16(ifr[16:18], unix.IFF_TUN|unix.IFF_NO_PI)
	if err := ioctl(fd, unix.TUNSETIFF, ifr); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("TUNSETIFF(%s): %w", name, err)
	}

	sfd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("socket: %w", err)
	}
	defer unix.Close(sfd)

	ifr = newIfreq(name)
	binary.LittleEndian.PutUint32(ifr[16:20], uint32(mtu))
	if err := ioctl(sfd, unix.SIOCSIFMTU, ifr); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("SIOCSIFMTU(%s, %d): %w", name, mtu, err)
	}

	if addr != "" {
		pfx, err := netip.ParsePrefix(addr)
		if err != nil || !pfx.Addr().Is4() {
			unix.Close(fd)
			return -1, fmt.Errorf("bad -addr %q (want IPv4 a.b.c.d/nn)", addr)
		}
		ip4 := pfx.Addr().As4()
		ifr = newIfreq(name)
		binary.LittleEndian.PutUint16(ifr[16:18], unix.AF_INET) // sin_family
		copy(ifr[20:24], ip4[:])                                // sin_addr
		if err := ioctl(sfd, unix.SIOCSIFADDR, ifr); err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("SIOCSIFADDR(%s, %s): %w", name, addr, err)
		}
		mask := net.CIDRMask(pfx.Bits(), 32)
		ifr = newIfreq(name)
		binary.LittleEndian.PutUint16(ifr[16:18], unix.AF_INET)
		copy(ifr[20:24], mask)
		if err := ioctl(sfd, unix.SIOCSIFNETMASK, ifr); err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("SIOCSIFNETMASK(%s, %s): %w", name, addr, err)
		}
	}

	ifr = newIfreq(name)
	if err := ioctl(sfd, unix.SIOCGIFFLAGS, ifr); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("SIOCGIFFLAGS(%s): %w", name, err)
	}
	flags := binary.LittleEndian.Uint16(ifr[16:18])
	binary.LittleEndian.PutUint16(ifr[16:18], flags|unix.IFF_UP)
	if err := ioctl(sfd, unix.SIOCSIFFLAGS, ifr); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("SIOCSIFFLAGS(%s): %w", name, err)
	}
	return fd, nil
}

func tunWait(fd int, timeoutMs int) (bool, error) {
	for {
		pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(pfd, timeoutMs)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return false, err
		}
		rev := pfd[0].Revents
		if rev&(unix.POLLERR|unix.POLLHUP|unix.POLLNVAL) != 0 {
			return false, fmt.Errorf("tun fd poll error (revents=0x%x)", rev)
		}
		return n > 0 && rev&unix.POLLIN != 0, nil
	}
}

// tunRead reads one packet. EAGAIN/EINTR are reported as (0, nil).
func tunRead(fd int, p []byte) (int, error) {
	for {
		n, err := unix.Read(fd, p)
		if err == unix.EINTR {
			continue
		}
		if err == unix.EAGAIN {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		return n, nil
	}
}

// tunWrite injects one packet; drops on EAGAIN instead of blocking.
func tunWrite(fd int, p []byte) error {
	_, err := unix.Write(fd, p)
	return err
}

// ---- outer UDP socket ----------------------------------------------------

// dialUDP opens the client's connected UDP socket. When mark != 0 the socket
// gets SO_MARK so policy routing can steer it out of the physical WAN.
func dialUDP(server string, mark int) (*net.UDPConn, error) {
	raddr, err := net.ResolveUDPAddr("udp", server)
	if err != nil {
		return nil, err
	}
	if raddr.IP == nil {
		return nil, fmt.Errorf("server address %q has no IP", server)
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	if mark > 0 {
		d.Control = func(network, address string, c syscall.RawConn) error {
			var serr error
			if err := c.Control(func(fd uintptr) {
				serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, mark)
			}); err != nil {
				return err
			}
			return serr
		}
	}
	c, err := d.Dial("udp", raddr.String())
	if err != nil {
		return nil, err
	}
	uc, ok := c.(*net.UDPConn)
	if !ok {
		c.Close()
		return nil, fmt.Errorf("unexpected conn type %T", c)
	}
	_ = uc.SetReadBuffer(1 << 20)
	_ = uc.SetWriteBuffer(1 << 20)
	return uc, nil
}
