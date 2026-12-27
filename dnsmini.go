package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// The console must stay small, so it carries tiny hand-written HTTP client and
// DNS stub helpers instead of net/http + net.Resolver (which drag in the whole
// TLS/PKI stack and x/text unicode tables).

// ---------------------------------------------------------------------------
// HTTP/1.1 GET over plain TCP (only what probeTunnel needs)
// ---------------------------------------------------------------------------

func defaultHTTPGet(ctx context.Context, rawURL string) (string, error) {
	rest, ok := strings.CutPrefix(rawURL, "http://")
	if !ok {
		return "", errors.New("仅支持 http:// 探测地址")
	}
	authority, path := rest, "/"
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = authority[i+1:]
	}
	host, port := authority, "80"
	if strings.HasPrefix(authority, "[") {
		if j := strings.IndexByte(authority, ']'); j > 0 {
			host = authority[1:j]
			if k := strings.IndexByte(authority[j:], ':'); k >= 0 {
				port = authority[j+k+1:]
			}
		}
	} else if strings.Count(authority, ":") == 1 {
		if k := strings.LastIndexByte(authority, ':'); k >= 0 {
			host, port = authority[:k], authority[k+1:]
		}
	}
	if host == "" || port == "" {
		return "", errors.New("探测地址无效")
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", errors.New("探测端口无效")
	}

	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := lookupHostIPs(ctx, host)
		if err != nil || len(ips) == 0 {
			return "", fmt.Errorf("无法解析 %s", host)
		}
		ip = ips[0]
	}

	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	d := net.Dialer{Timeout: 5 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	req := "GET " + path + " HTTP/1.1\r\nHost: " + authority + "\r\nUser-Agent: mtun-web/1\r\nAccept: */*\r\nConnection: close\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil && len(raw) == 0 {
		return "", err
	}
	head, body, ok := strings.Cut(string(raw), "\r\n\r\n")
	if !ok {
		return "", errors.New("响应格式无效")
	}
	statusLine, _, _ := strings.Cut(head, "\r\n")
	parts := strings.Fields(statusLine)
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "HTTP/") {
		return "", errors.New("响应格式无效")
	}
	if parts[1] != "200" {
		return "", fmt.Errorf("HTTP %s", parts[1])
	}
	// strip chunked framing / trailing whitespace and keep the first token
	s := strings.TrimSpace(body)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s, nil
}

// ---------------------------------------------------------------------------
// minimal DNS stub resolver (A / AAAA over UDP)
// ---------------------------------------------------------------------------

func lookupHostIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return nil, errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	servers := resolverServers()
	if len(servers) == 0 {
		return nil, errors.New("no resolver configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var v4, v6 []net.IP
	var lastErr error
	for _, srv := range servers {
		if len(v6) == 0 {
			if ips, err := dnsQuery(ctx, srv, host, 28); err == nil {
				v6 = ips
			} else {
				lastErr = err
			}
		}
		if len(v4) == 0 {
			if ips, err := dnsQuery(ctx, srv, host, 1); err == nil {
				v4 = ips
			} else {
				lastErr = err
			}
		}
		if len(v4) > 0 || len(v6) > 0 {
			break
		}
	}
	out := append(append([]net.IP{}, v6...), v4...)
	if len(out) == 0 {
		if lastErr == nil {
			lastErr = errors.New("no address records")
		}
		return nil, lastErr
	}
	return out, nil
}

func resolverServers() []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, _, err := net.SplitHostPort(s); err != nil {
			s = net.JoinHostPort(s, "53")
		}
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	// local dnsmasq first, then whatever /etc/resolv.conf points at
	add("127.0.0.1")
	if b, err := os.ReadFile("/etc/resolv.conf"); err == nil && len(b) <= 8192 {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && f[0] == "nameserver" {
				add(f[1])
			}
		}
	}
	return out
}

func dnsQuery(ctx context.Context, server, host string, qtype uint16) ([]net.IP, error) {
	msg := make([]byte, 12, 512)
	var idb [2]byte
	if _, err := rand.Read(idb[:]); err != nil {
		return nil, err
	}
	binary.BigEndian.PutUint16(msg[0:2], binary.BigEndian.Uint16(idb[:]))
	binary.BigEndian.PutUint16(msg[2:4], 0x0100) // RD
	binary.BigEndian.PutUint16(msg[4:6], 1)      // QDCOUNT
	name := strings.TrimSuffix(host, ".")
	total := 0
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			continue
		}
		if len(label) > 63 || total+len(label)+1 > 250 {
			return nil, errors.New("hostname too long")
		}
		total += len(label) + 1
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0)
	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], 1)
	msg = append(msg, tail[:]...)

	queryID := binary.BigEndian.Uint16(msg[0:2])
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write(msg); err != nil {
		return nil, err
	}
	resp := make([]byte, 1024)
	n, err := conn.Read(resp)
	if err != nil {
		return nil, err
	}
	resp = resp[:n]
	if len(resp) < 12 || binary.BigEndian.Uint16(resp[0:2]) != queryID {
		return nil, errors.New("bad dns response")
	}
	flags := binary.BigEndian.Uint16(resp[2:4])
	if flags&0x8000 == 0 || flags&0x000f != 0 {
		return nil, fmt.Errorf("dns rcode %d", flags&0x000f)
	}
	qd := int(binary.BigEndian.Uint16(resp[4:6]))
	an := int(binary.BigEndian.Uint16(resp[6:8]))
	off := 12
	for i := 0; i < qd; i++ {
		var ok bool
		off, ok = skipDNSName(resp, off)
		if !ok || off+4 > len(resp) {
			return nil, errors.New("bad dns response")
		}
		off += 4
	}
	var out []net.IP
	for i := 0; i < an; i++ {
		next, ok := skipDNSName(resp, off)
		if !ok || next+10 > len(resp) {
			return nil, errors.New("bad dns response")
		}
		typ := binary.BigEndian.Uint16(resp[next : next+2])
		rdlen := int(binary.BigEndian.Uint16(resp[next+8 : next+10]))
		rd := next + 10
		if rd+rdlen > len(resp) {
			return nil, errors.New("bad dns response")
		}
		if typ == qtype && typ == 1 && rdlen == 4 {
			out = append(out, net.IPv4(resp[rd], resp[rd+1], resp[rd+2], resp[rd+3]))
		} else if typ == qtype && typ == 28 && rdlen == 16 {
			ip := make(net.IP, 16)
			copy(ip, resp[rd:rd+16])
			out = append(out, ip)
		}
		off = rd + rdlen
	}
	if len(out) == 0 {
		return nil, errors.New("no address records")
	}
	return out, nil
}

func skipDNSName(msg []byte, off int) (int, bool) {
	for i := 0; i < 64; i++ {
		if off >= len(msg) {
			return 0, false
		}
		b := msg[off]
		switch {
		case b == 0:
			return off + 1, true
		case b&0xc0 == 0xc0:
			if off+2 > len(msg) {
				return 0, false
			}
			return off + 2, true
		case b&0xc0 != 0:
			return 0, false
		default:
			off += 1 + int(b)
		}
	}
	return 0, false
}
