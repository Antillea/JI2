package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// mini JSON
// ---------------------------------------------------------------------------

func TestMiniJSONMarshal(t *testing.T) {
	type inner struct {
		Name string `json:"name"`
		Flag bool   `json:"flag,omitempty"`
	}
	cases := []struct {
		name string
		in   any
	}{
		{"string", "hello \"world\" \\ \n\t\r \x01 中文 \u2028"},
		{"invalid utf8", "bad\xff\xfeend"},
		{"int", 42},
		{"neg", -7},
		{"uint", uint64(18446744073709551615)},
		{"float", 0.25},
		{"bool", true},
		{"nil", nil},
		{"nil slice", []string(nil)},
		{"empty slice", []string{}},
		{"slice", []string{"a", "b"}},
		{"map", map[string]any{"b": 2, "a": "x", "c": true, "d": nil}},
		{"nested", map[string]any{"list": []any{1.0, "two", false}, "obj": inner{Name: "n"}}},
		{"struct", inner{Name: "x", Flag: true}},
		{"struct omitempty", inner{Name: "y"}},
		{"status", webStatus{System: webSysStatus{Hostname: "mtun", Load1: 0.5}, Network: webNetStatus{LANIP: "192.168.77.1", WAN: webWANStatus{Up: true, IPv4: []string{"198.51.100.2/24"}}}}},
		{"probe", probeResult{ServerIP: "2001:db8::1", EgressIP: "203.0.113.5"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := marshalJSON(tc.in)
			if !json.Valid(got) {
				t.Fatalf("invalid JSON: %s", got)
			}
			var want any
			wantB, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(wantB, &want); err != nil {
				t.Fatal(err)
			}
			var gotV any
			if err := json.Unmarshal(got, &gotV); err != nil {
				t.Fatalf("unmarshal ours: %v (%s)", err, got)
			}
			if !reflect.DeepEqual(gotV, want) {
				t.Fatalf("mismatch\n got: %s\nwant: %s", got, wantB)
			}
		})
	}
	// deterministic map ordering
	if a, b := string(marshalJSON(map[string]any{"z": 1, "a": 2})), string(marshalJSON(map[string]any{"z": 1, "a": 2})); a != b || a != `{"a":2,"z":1}` {
		t.Fatalf("map order not deterministic: %s / %s", a, b)
	}
}

func TestMiniJSONDecode(t *testing.T) {
	type sub struct {
		Addr string `json:"address"`
		Mask int    `json:"mask"`
	}
	type payload struct {
		Name   string   `json:"name"`
		Count  int      `json:"count"`
		Big    int64    `json:"big"`
		Ratio  float64  `json:"ratio"`
		On     bool     `json:"on"`
		Tags   []string `json:"tags"`
		Subs   []sub    `json:"subs"`
		Any    any      `json:"any"`
		Nested sub      `json:"nested"`
		Skip   string   `json:"-"`
	}
	raw := `{
		"name": "a\"b\\c\/d\n\u4e2d\u6587\ud83d\ude00",
		"count": -12, "big": 9007199254740991, "ratio": 1.5e-2, "on": true,
		"tags": ["x", "y"], "subs": [{"address":"1.2.3.4","mask":24}],
		"any": {"k": [1, null, "v"]}, "nested": {"address": "::1", "mask": 128},
		"unknown": {"ignored": true}, "Skip": "ignored"
	}`
	var p payload
	if err := decodeJSON([]byte(raw), &p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if p.Name != "a\"b\\c/d\n中文😀" || p.Count != -12 || p.Big != 9007199254740991 || p.Ratio != 0.015 || !p.On {
		t.Fatalf("unexpected scalars: %+v", p)
	}
	if !reflect.DeepEqual(p.Tags, []string{"x", "y"}) || !reflect.DeepEqual(p.Subs, []sub{{"1.2.3.4", 24}}) || p.Nested != (sub{"::1", 128}) {
		t.Fatalf("unexpected composites: %+v", p)
	}
	if p.Skip != "" {
		t.Fatalf("ignored field was set: %q", p.Skip)
	}

	bad := []string{
		``, `{`, `[]`, `{"name": 1}`, `{"count": "x"}`, `{"count": 1.5}`, `{"count": true}`,
		`{"tags": "notarray"}`, `{"on": "true"}`, `{"name": "unterminated}`,
		`{"name": "\q"}`, `{"name": "\u12"}`, `{"a":1,}`, `{"a":1} extra`,
		`{"a":01}`, `{"a":+1}`, `{"a":.5}`, `{"a":1e}`, `{"name":"\x01"}`,
		`[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]`,
	}
	for _, s := range bad {
		var p payload
		if err := decodeJSON([]byte(s), &p); err == nil {
			t.Fatalf("expected error for %q", s)
		}
	}
	var target map[string]any
	if err := decodeJSON([]byte(`{"mask": 24, "text": "ok", "list": ["a"]}`), &target); err != nil {
		t.Fatalf("decode into map: %v", err)
	}
	if target["text"] != "ok" || target["mask"] != float64(24) {
		t.Fatalf("unexpected map: %v", target)
	}
}

func TestJSONEmptyBodyRejected(t *testing.T) {
	var dst struct {
		A string `json:"a"`
	}
	if err := readJSONBody(nil, &webReq{}, &dst); err == nil {
		t.Fatal("empty body should fail")
	}
	if err := readJSONBody(nil, &webReq{body: []byte(`{"a":"b"}`)}, &dst); err != nil || dst.A != "b" {
		t.Fatalf("valid body failed: %v %+v", err, dst)
	}
}

// ---------------------------------------------------------------------------
// mini HTTP server / client
// ---------------------------------------------------------------------------

func startMiniMux(t *testing.T) string {
	t.Helper()
	mux := &webMux{}
	mux.handle("GET", "/a", func(w *webResp, r *webReq) {
		w.Header().Set("Content-Type", "text/plain")
		if r.Query("n") != "" {
			_, _ = w.Write([]byte("q=" + r.Query("n")))
			return
		}
		_, _ = w.Write([]byte("hello"))
	})
	mux.handle("POST", "/a", func(w *webResp, r *webReq) {
		var in struct {
			Name string `json:"name"`
		}
		if err := readJSONBody(w, r, &in); err != nil {
			writeErr(w, statusBadRequest, err.Error())
			return
		}
		writeJSON(w, statusOK, map[string]any{"echo": in.Name})
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() { _ = serveWebListener(ln, mux.Serve) }()
	return ln.Addr().String()
}

func rawRoundTrip(t *testing.T, addr, payload string) string {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(io.LimitReader(c, 1<<20))
	return string(b)
}

func TestHTTPServerBasics(t *testing.T) {
	addr := startMiniMux(t)

	resp := rawRoundTrip(t, addr, "GET /a?n=5 HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(resp, "HTTP/1.1 200 OK\r\n") {
		t.Fatalf("bad status line: %q", resp)
	}
	if !strings.Contains(resp, "Content-Length: 3\r\n") || !strings.HasSuffix(resp, "\r\n\r\nq=5") {
		t.Fatalf("unexpected response: %q", resp)
	}
	for _, h := range []string{"Content-Security-Policy: ", "X-Frame-Options: DENY", "X-Content-Type-Options: nosniff", "Referrer-Policy: no-referrer", "Connection: close"} {
		if !strings.Contains(resp, h) {
			t.Fatalf("missing header %q in %q", h, resp)
		}
	}

	// HEAD: headers + Content-Length of the body, no body
	head := rawRoundTrip(t, addr, "HEAD /a HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") || !strings.Contains(head, "Content-Length: 5\r\n") || !strings.HasSuffix(head, "\r\n\r\n") {
		t.Fatalf("unexpected HEAD response: %q", head)
	}

	// JSON POST round trip
	postBody := `{"name":"测试"}`
	post := rawRoundTrip(t, addr, "POST /a HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: "+strconv.Itoa(len(postBody))+"\r\nConnection: close\r\n\r\n"+postBody)
	if !strings.HasPrefix(post, "HTTP/1.1 200 OK\r\n") || !strings.Contains(post, "application/json; charset=utf-8") || !strings.Contains(post, `{"echo":"测试"}`) {
		t.Fatalf("unexpected POST response: %q", post)
	}
	// invalid JSON body -> 400 JSON error
	bad := rawRoundTrip(t, addr, "POST /a HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\nConnection: close\r\n\r\nabc")
	if !strings.HasPrefix(bad, "HTTP/1.1 400 Bad Request\r\n") || !strings.Contains(bad, `"error"`) {
		t.Fatalf("unexpected bad-body response: %q", bad)
	}

	// unknown path -> 404; wrong method on known path -> 405 with Allow
	if got := rawRoundTrip(t, addr, "GET /nope HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"); !strings.HasPrefix(got, "HTTP/1.1 404 Not Found\r\n") {
		t.Fatalf("unexpected 404 response: %q", got)
	}
	got := rawRoundTrip(t, addr, "PUT /a HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(got, "HTTP/1.1 405 Method Not Allowed\r\n") || !strings.Contains(got, "Allow: GET, POST\r\n") {
		t.Fatalf("unexpected 405 response: %q", got)
	}
}

func TestHTTPServerKeepAliveAndLimits(t *testing.T) {
	addr := startMiniMux(t)

	// two requests on one connection (second asks to close)
	two := rawRoundTrip(t, addr, "GET /a HTTP/1.1\r\nHost: x\r\n\r\nGET /a?n=2 HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if strings.Count(two, "HTTP/1.1 200 OK\r\n") != 2 || !strings.HasSuffix(two, "\r\n\r\nq=2") {
		t.Fatalf("keep-alive failed: %q", two)
	}

	// malformed requests
	for _, raw := range []string{
		"GARBAGE\r\n\r\n",
		"GET /a HTTP/9.9\r\n\r\n",
		"GET /a HTTP/1.1\r\nBad Header\r\n\r\n",
		"GET /a HTTP/1.1\r\n folded: yes\r\n\r\n",
	} {
		if got := rawRoundTrip(t, addr, raw); !strings.HasPrefix(got, "HTTP/1.1 400 Bad Request\r\n") {
			t.Fatalf("expected 400 for %q, got %q", raw, got)
		}
	}
	// chunked request body is rejected rather than mis-parsed
	if got := rawRoundTrip(t, addr, "POST /a HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n"); !strings.HasPrefix(got, "HTTP/1.1 501 Not Implemented\r\n") {
		t.Fatalf("expected 501, got %q", got)
	}
	// oversized body
	if got := rawRoundTrip(t, addr, "POST /a HTTP/1.1\r\nHost: x\r\nContent-Length: 100000\r\n\r\n"); !strings.HasPrefix(got, "HTTP/1.1 413 Payload Too Large\r\n") {
		t.Fatalf("expected 413, got %q", got)
	}
	// oversized header block
	huge := "GET /a HTTP/1.1\r\nHost: x\r\nX-Pad: " + strings.Repeat("a", webMaxHeaderBytes+100) + "\r\n\r\n"
	if got := rawRoundTrip(t, addr, huge); !strings.HasPrefix(got, "HTTP/1.1 431 ") {
		t.Fatalf("expected 431, got %q", got)
	}

	// Expect: 100-continue
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	expectBody := `{"name":"ok"}`
	_, _ = c.Write([]byte("POST /a HTTP/1.1\r\nHost: x\r\nContent-Length: " + strconv.Itoa(len(expectBody)) + "\r\nExpect: 100-continue\r\nConnection: close\r\n\r\n"))
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil || line != "HTTP/1.1 100 Continue\r\n" {
		t.Fatalf("expected 100 Continue, got %q err=%v", line, err)
	}
	// drain the empty line after 100 Continue, then send the body
	if l, _ := br.ReadString('\n'); l != "\r\n" {
		t.Fatalf("unexpected after 100: %q", l)
	}
	_, _ = c.Write([]byte(expectBody))
	rest, _ := io.ReadAll(br)
	if !strings.Contains(string(rest), `{"echo":"ok"}`) {
		t.Fatalf("unexpected 100-continue response: %q", rest)
	}
}

func TestHTTPServerPanicRecovered(t *testing.T) {
	mux := &webMux{}
	mux.handle("GET", "/boom", func(w *webResp, r *webReq) { panic("boom") })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() { _ = serveWebListener(ln, mux.Serve) }()
	got := rawRoundTrip(t, ln.Addr().String(), "GET /boom HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(got, "HTTP/1.1 500 Internal Server Error\r\n") {
		t.Fatalf("expected 500 after panic, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// raw HTTP GET probe
// ---------------------------------------------------------------------------

func TestDefaultHTTPGetAgainstFakeServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	reqCh := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
				br := bufio.NewReader(c)
				var b strings.Builder
				for {
					l, err := br.ReadString('\n')
					b.WriteString(l)
					if err != nil || l == "\r\n" {
						break
					}
				}
				req := b.String()
				reqCh <- req
				if strings.Contains(req, "GET /bad") {
					_, _ = c.Write([]byte("HTTP/1.1 500 Internal Server Error\r\nContent-Length: 0\r\n\r\n"))
					return
				}
				_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 13\r\nConnection: close\r\n\r\n203.0.113.7\n\n"))
			}(c)
		}
	}()

	out, err := defaultHTTPGet(context.Background(), "http://"+ln.Addr().String()+"/ip")
	if err != nil || out != "203.0.113.7" {
		t.Fatalf("defaultHTTPGet = %q, %v", out, err)
	}
	firstReq := <-reqCh
	if !strings.Contains(firstReq, "GET /ip HTTP/1.1\r\n") || !strings.Contains(firstReq, "Host: "+ln.Addr().String()+"\r\n") || !strings.Contains(firstReq, "Connection: close\r\n") {
		t.Fatalf("unexpected probe request: %q", firstReq)
	}
	if _, err := defaultHTTPGet(context.Background(), "http://"+ln.Addr().String()+"/bad"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
	if _, err := defaultHTTPGet(context.Background(), "https://example.com/"); err == nil {
		t.Fatal("https should be rejected by the tiny probe client")
	}
}

// ---------------------------------------------------------------------------
// DNS stub
// ---------------------------------------------------------------------------

func TestDNSQueryAgainstFakeServer(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 17 {
				continue
			}
			// find end of question (qname + qtype/qclass)
			off := 12
			for off < n && buf[off] != 0 {
				off += int(buf[off]) + 1
			}
			qend := off + 5
			if qend > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(buf[off+1 : off+3])
			resp := make([]byte, 0, qend+16)
			resp = append(resp, buf[0], buf[1], 0x81, 0x80, 0x00, 0x01, 0x00, 0x01, 0, 0, 0, 0)
			resp = append(resp, buf[12:qend]...)
			resp = append(resp, 0xc0, 0x0c) // pointer to question name
			resp = append(resp, byte(qtype>>8), byte(qtype))
			resp = append(resp, 0, 1, 0, 0, 0, 60)
			if qtype == 1 {
				resp = append(resp, 0, 4, 203, 0, 113, 7)
			} else {
				resp = append(resp, 0, 16)
				resp = append(resp, net.ParseIP("2001:db8::42").To16()...)
			}
			_, _ = pc.WriteTo(resp, addr)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := dnsQuery(ctx, pc.LocalAddr().String(), "example.com", 1)
	if err != nil || len(ips) != 1 || ips[0].String() != "203.0.113.7" {
		t.Fatalf("A query = %v, %v", ips, err)
	}
	ips, err = dnsQuery(ctx, pc.LocalAddr().String(), "example.com", 28)
	if err != nil || len(ips) != 1 || ips[0].String() != "2001:db8::42" {
		t.Fatalf("AAAA query = %v, %v", ips, err)
	}
}

func TestDNSQueryRejectsBadResponse(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		// wrong ID + rcode NXDOMAIN
		resp := make([]byte, 12)
		if n >= 12 {
			copy(resp, buf[:2])
		}
		resp[1] ^= 0xff
		_, _ = pc.WriteTo(resp, addr)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := dnsQuery(ctx, pc.LocalAddr().String(), "example.com", 1); err == nil {
		t.Fatal("expected error for mismatched ID")
	}
}
