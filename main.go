package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const defaultMTU = 1360

func fatal(err error) {
	log.Printf("mtun: fatal: %v", err)
	os.Exit(1)
}

func usage() {
	fmt.Fprintf(os.Stderr, `mtun - minimal encrypted IP tunnel (TUN over UDP, ChaCha20-Poly1305)

usage:
  mtun genkey                       print a random base64 32-byte key
  mtun client -s HOST:PORT -k KEY   run the router/client side
  mtun server -l :8443 -k KEY       run the VPS/server side
  mtun web -listen :80              serve the LAN web console (embedded HTML UI)

run with "client -h" or "server -h" for the full flag list
`)
}

func loadKey(v string) ([]byte, error) {
	s := strings.TrimSpace(v)
	if s == "" {
		s = strings.TrimSpace(os.Getenv("MTUN_KEY"))
	}
	if s == "" {
		return nil, errors.New("missing -k (or MTUN_KEY env)")
	}
	k, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("key is not valid base64: %w", err)
	}
	if len(k) != keySize {
		return nil, fmt.Errorf("key must decode to %d bytes, got %d", keySize, len(k))
	}
	return k, nil
}

func installSignalHandler() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ch
		os.Exit(0)
	}()
}

func runClient(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	tunName := fs.String("tun", "mtun0", "tun device name")
	mtu := fs.Int("mtu", defaultMTU, "tun MTU; outer IPv6 packet is mtu+76 bytes")
	addr := fs.String("addr", "10.8.0.1/24", "IPv4 address/prefix assigned to the tun device")
	keyStr := fs.String("k", "", "base64 32-byte pre-shared key (or MTUN_KEY env)")
	server := fs.String("s", "", "server address host:port, e.g. [2001:db8::1]:8443")
	mark := fs.Uint("mark", 0, "SO_MARK for the outer UDP socket (0 = disabled)")
	keepalive := fs.Duration("keepalive", 8*time.Second, "keepalive interval")
	_ = fs.Parse(args)

	if *server == "" {
		fs.Usage()
		os.Exit(2)
	}
	if *mtu < 576 || *mtu > 1400 {
		fatal(fmt.Errorf("-mtu must be between 576 and 1400 (got %d)", *mtu))
	}
	if *keepalive < 2*time.Second {
		fatal(errors.New("-keepalive must be >= 2s"))
	}
	psk, err := loadKey(*keyStr)
	if err != nil {
		fatal(err)
	}

	conn, err := dialUDP(*server, int(*mark))
	if err != nil {
		fatal(fmt.Errorf("dial %s: %w", *server, err))
	}
	tunFd, err := openTun(*tunName, *mtu, *addr)
	if err != nil {
		fatal(err)
	}
	installSignalHandler()
	startStatsWriter("client")

	var st atomic.Pointer[session]
	go clientRx(&st, conn, psk, tunFd, *keepalive)
	log.Printf("mtun: client tun=%s addr=%s mtu=%d -> %s", *tunName, *addr, *mtu, *server)

	send := func(pkt []byte, _ *session) error {
		_, err := conn.Write(pkt)
		return err
	}
	if err := txLoop(&st, tunFd, *mtu, *keepalive, send); err != nil {
		fatal(err)
	}
}

func runServer(args []string) {
	fs := flag.NewFlagSet("server", flag.ExitOnError)
	tunName := fs.String("tun", "mtun0", "tun device name")
	mtu := fs.Int("mtu", defaultMTU, "tun MTU; must match the client")
	addr := fs.String("addr", "10.8.0.2/24", "IPv4 address/prefix assigned to the tun device")
	keyStr := fs.String("k", "", "base64 32-byte pre-shared key (or MTUN_KEY env)")
	listen := fs.String("l", ":8443", "UDP listen address (use :port for dual-stack)")
	_ = fs.Parse(args)

	if *mtu < 576 || *mtu > 1400 {
		fatal(fmt.Errorf("-mtu must be between 576 and 1400 (got %d)", *mtu))
	}
	psk, err := loadKey(*keyStr)
	if err != nil {
		fatal(err)
	}

	laddr, err := net.ResolveUDPAddr("udp", *listen)
	if err != nil {
		fatal(fmt.Errorf("resolve listen %q: %w", *listen, err))
	}
	conn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		fatal(fmt.Errorf("listen %s: %w", *listen, err))
	}
	_ = conn.SetReadBuffer(4 << 20)
	_ = conn.SetWriteBuffer(4 << 20)

	tunFd, err := openTun(*tunName, *mtu, *addr)
	if err != nil {
		fatal(err)
	}
	installSignalHandler()
	startStatsWriter("server")

	var st atomic.Pointer[session]
	go serverRx(&st, conn, psk, tunFd)
	log.Printf("mtun: server tun=%s addr=%s mtu=%d listen=%s", *tunName, *addr, *mtu, conn.LocalAddr())

	send := func(pkt []byte, s *session) error {
		_, err := conn.WriteToUDPAddrPort(pkt, s.peer)
		return err
	}
	if err := txLoop(&st, tunFd, *mtu, 0, send); err != nil {
		fatal(err)
	}
}

func main() {
	log.SetFlags(log.LstdFlags)
	log.SetPrefix("")
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "genkey":
		k := make([]byte, keySize)
		if _, err := rand.Read(k); err != nil {
			fatal(err)
		}
		fmt.Println(base64.StdEncoding.EncodeToString(k))
	case "client":
		runClient(os.Args[2:])
	case "server":
		runServer(os.Args[2:])
	case "web":
		runWeb(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}
