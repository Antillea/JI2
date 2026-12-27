package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Minimal HTTP/1.1 server used by the embedded web console. It deliberately
// avoids net/http: on small flash devices the standard library server pulls in
// crypto/tls, crypto/x509 and the FIPS modules, which nearly triples the static
// binary. This implementation only covers what the console needs: same-origin
// static assets + JSON API on a trusted LAN.

const (
	webMaxHeaderBytes   = 16 << 10
	webReadHeaderTimout = 5 * time.Second // kept for reference; read timeout below covers header+body
	webReadTimeout      = 15 * time.Second
	webWriteTimeout     = 45 * time.Second
	webIdleTimeout      = 60 * time.Second

	statusOK                  = 200
	statusBadRequest          = 400
	statusUnauthorized        = 401
	statusForbidden           = 403
	statusNotFound            = 404
	statusMethodNotAllowed    = 405
	statusRequestEntityTooBig = 413
	statusTooManyRequests     = 429
	statusHeaderFieldsTooBig  = 431
	statusInternalServerError = 500
	statusNotImplemented      = 501
)

// ---------------------------------------------------------------------------
// request / response
// ---------------------------------------------------------------------------

type webHeader struct {
	m map[string]string // lower-case keys
}

func (h *webHeader) Set(k, v string) {
	if h.m == nil {
		h.m = make(map[string]string, 8)
	}
	h.m[strings.ToLower(k)] = v
}

func (h *webHeader) Get(k string) string {
	if h.m == nil {
		return ""
	}
	return h.m[strings.ToLower(k)]
}

func (h *webHeader) Add(k, v string) {
	if h.m == nil {
		h.m = make(map[string]string, 8)
	}
	lk := strings.ToLower(k)
	if prev, ok := h.m[lk]; ok && prev != "" {
		h.m[lk] = prev + ", " + v
	} else {
		h.m[lk] = v
	}
}

func (h *webHeader) Del(k string) {
	if h.m != nil {
		delete(h.m, strings.ToLower(k))
	}
}

type webReq struct {
	Method     string
	Path       string
	RawQuery   string
	RemoteAddr string
	Proto      string
	header     webHeader
	body       []byte
	ctx        context.Context
}

func (r *webReq) Context() context.Context { return r.ctx }

func (r *webReq) Cookie(name string) string {
	raw := r.header.Get("cookie")
	for raw != "" {
		var part string
		if i := strings.IndexByte(raw, ';'); i >= 0 {
			part, raw = raw[:i], raw[i+1:]
		} else {
			part, raw = raw, ""
		}
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (r *webReq) Query(key string) string {
	q := r.RawQuery
	for q != "" {
		var part string
		if i := strings.IndexByte(q, '&'); i >= 0 {
			part, q = q[:i], q[i+1:]
		} else {
			part, q = q, ""
		}
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		if queryUnescape(k) == key {
			return queryUnescape(v)
		}
	}
	return ""
}

func queryUnescape(s string) string {
	if !strings.ContainsAny(s, "%+") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s):
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func pathUnescape(s string) string {
	if !strings.ContainsAny(s, "%") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) {
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

type webResp struct {
	code int
	hdr  webHeader
	body []byte
}

func newWebResp() *webResp {
	return &webResp{hdr: webHeader{m: make(map[string]string, 8)}}
}

func (w *webResp) Header() *webHeader { return &w.hdr }

func (w *webResp) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}

func (w *webResp) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = statusOK
	}
	w.body = append(w.body, b...)
	return len(b), nil
}

// ---------------------------------------------------------------------------
// routing
// ---------------------------------------------------------------------------

type webHandler func(w *webResp, r *webReq)

type webRoute struct {
	method string
	path   string
	h      webHandler
}

type webMux struct {
	routes []webRoute
}

func (m *webMux) handle(method, path string, h webHandler) {
	m.routes = append(m.routes, webRoute{method: method, path: path, h: h})
}

func (m *webMux) Serve(w *webResp, r *webReq) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")

	pathExists := false
	var allowed []string
	for _, rt := range m.routes {
		if rt.path != r.Path {
			continue
		}
		pathExists = true
		if rt.method == r.Method || (rt.method == "GET" && r.Method == "HEAD") {
			rt.h(w, r)
			return
		}
		allowed = append(allowed, rt.method)
	}
	if pathExists {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeErr(w, statusMethodNotAllowed, "方法不允许")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(statusNotFound)
	_, _ = w.Write([]byte("404 page not found\n"))
}

// ---------------------------------------------------------------------------
// server
// ---------------------------------------------------------------------------

func serveWeb(addr string, h webHandler) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serveWebListener(ln, h)
}

func serveWebListener(ln net.Listener, h webHandler) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(30 * time.Second)
			_ = tc.SetNoDelay(true)
		}
		go serveWebConn(c, h)
	}
}

type webProtoError struct {
	code int
	msg  string
}

func (e *webProtoError) Error() string { return e.msg }

func serveWebConn(c net.Conn, h webHandler) {
	defer c.Close()
	defer func() {
		if v := recover(); v != nil {
			log.Printf("web: panic serving %s: %v", c.RemoteAddr(), v)
		}
	}()
	remote := c.RemoteAddr().String()
	br := bufio.NewReaderSize(c, 4096)
	bw := bufio.NewWriterSize(c, 8192)

	for {
		_ = c.SetReadDeadline(time.Now().Add(webReadTimeout))
		req, err := readWebRequest(br, bw, remote)
		if err != nil {
			var pe *webProtoError
			if errors.As(err, &pe) {
				writeWebProtoError(bw, pe.code, pe.msg)
				_ = bw.Flush()
			}
			return
		}

		resp := newWebResp()
		func() {
			defer func() {
				if v := recover(); v != nil {
					log.Printf("web: panic handling %s %s: %v", req.Method, req.Path, v)
					resp = newWebResp()
					writeErr(resp, statusInternalServerError, "内部错误")
				}
			}()
			h(resp, req)
		}()

		closeConn := shouldCloseConn(req)
		_ = c.SetWriteDeadline(time.Now().Add(webWriteTimeout))
		writeWebResp(bw, req, resp, closeConn)
		if err := bw.Flush(); err != nil {
			return
		}
		if closeConn {
			return
		}
	}
}

func shouldCloseConn(r *webReq) bool {
	conn := strings.ToLower(r.header.Get("connection"))
	tokens := strings.Split(conn, ",")
	has := func(want string) bool {
		for _, t := range tokens {
			if strings.TrimSpace(t) == want {
				return true
			}
		}
		return false
	}
	if r.Proto == "HTTP/1.0" {
		return !has("keep-alive")
	}
	return has("close")
}

func readWebLine(br *bufio.Reader, max int) (string, error) {
	var buf []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return "", &webProtoError{statusHeaderFieldsTooBig, "line too long"}
		}
		buf = append(buf, frag...)
		if err == nil {
			break
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return "", err
	}
	n := len(buf)
	if n > 0 && buf[n-1] == '\n' {
		n--
	}
	if n > 0 && buf[n-1] == '\r' {
		n--
	}
	return string(buf[:n]), nil
}

func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func readWebRequest(br *bufio.Reader, bw *bufio.Writer, remote string) (*webReq, error) {
	var line string
	for i := 0; ; i++ {
		l, err := readWebLine(br, 8192)
		if err != nil {
			return nil, err
		}
		if l != "" {
			line = l
			break
		}
		if i >= 2 {
			return nil, &webProtoError{statusBadRequest, "bad request"}
		}
	}
	method, rest, ok := strings.Cut(line, " ")
	if !ok || !validToken(method) || len(method) > 16 {
		return nil, &webProtoError{statusBadRequest, "bad request"}
	}
	target, proto, ok := strings.Cut(rest, " ")
	if !ok || target == "" || !strings.HasPrefix(target, "/") && !strings.Contains(target, "://") {
		return nil, &webProtoError{statusBadRequest, "bad request"}
	}
	if proto != "HTTP/1.1" && proto != "HTTP/1.0" {
		return nil, &webProtoError{statusBadRequest, "bad request"}
	}

	hdr := webHeader{m: make(map[string]string, 8)}
	total := len(line) + 2
	for {
		l, err := readWebLine(br, 8192)
		if err != nil {
			return nil, err
		}
		total += len(l) + 2
		if total > webMaxHeaderBytes {
			return nil, &webProtoError{statusHeaderFieldsTooBig, "request header too large"}
		}
		if l == "" {
			break
		}
		if l[0] == ' ' || l[0] == '\t' {
			return nil, &webProtoError{statusBadRequest, "bad request"}
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok || !validToken(k) {
			return nil, &webProtoError{statusBadRequest, "bad request"}
		}
		hdr.Add(k, strings.TrimSpace(v))
	}

	if te := hdr.Get("transfer-encoding"); te != "" && !strings.EqualFold(te, "identity") {
		return nil, &webProtoError{statusNotImplemented, "chunked request body is not supported"}
	}
	bodyLen := 0
	if s := hdr.Get("content-length"); s != "" {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < 0 {
			return nil, &webProtoError{statusBadRequest, "bad content-length"}
		}
		if n > webMaxBodyBytes {
			return nil, &webProtoError{statusRequestEntityTooBig, "request body too large"}
		}
		bodyLen = n
	}
	var body []byte
	if bodyLen > 0 {
		if strings.Contains(strings.ToLower(hdr.Get("expect")), "100-continue") {
			_, _ = bw.WriteString("HTTP/1.1 100 Continue\r\n\r\n")
			if err := bw.Flush(); err != nil {
				return nil, err
			}
		}
		body = make([]byte, bodyLen)
		if _, err := io.ReadFull(br, body); err != nil {
			return nil, err
		}
	}

	// absolute-form target: strip scheme://authority
	if i := strings.Index(target, "://"); i >= 0 {
		rest := target[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			target = rest[j:]
		} else {
			target = "/"
		}
	}
	path, rawq, _ := strings.Cut(target, "?")
	if i := strings.IndexByte(path, '#'); i >= 0 {
		path = path[:i]
	}
	path = pathUnescape(path)

	return &webReq{
		Method:     method,
		Path:       path,
		RawQuery:   rawq,
		RemoteAddr: remote,
		Proto:      proto,
		header:     hdr,
		body:       body,
		ctx:        context.Background(),
	}, nil
}

func writeWebProtoError(bw *bufio.Writer, code int, msg string) {
	body := msg + "\n"
	_, _ = fmt.Fprintf(bw, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, webStatusText(code), len(body), body)
}

func writeWebResp(bw *bufio.Writer, req *webReq, resp *webResp, closeConn bool) {
	code := resp.code
	if code == 0 {
		code = statusOK
	}
	resp.hdr.Set("Content-Length", strconv.Itoa(len(resp.body)))
	if resp.hdr.Get("Date") == "" {
		resp.hdr.Set("Date", time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT"))
	}
	if closeConn {
		resp.hdr.Set("Connection", "close")
	} else {
		resp.hdr.Set("Connection", "keep-alive")
	}
	_, _ = fmt.Fprintf(bw, "HTTP/1.1 %d %s\r\n", code, webStatusText(code))

	keys := make([]string, 0, len(resp.hdr.m))
	for k := range resp.hdr.m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		_, _ = fmt.Fprintf(bw, "%s: %s\r\n", webCanonicalHeader(k), webSanitizeHeaderValue(resp.hdr.m[k]))
	}
	_, _ = bw.WriteString("\r\n")
	if req.Method != "HEAD" && len(resp.body) > 0 {
		_, _ = bw.Write(resp.body)
	}
}

func webCanonicalHeader(k string) string {
	b := []byte(k)
	up := true
	for i, c := range b {
		if up && 'a' <= c && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
		up = c == '-'
	}
	return string(b)
}

func webSanitizeHeaderValue(v string) string {
	if !strings.ContainsAny(v, "\r\n") {
		return v
	}
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(v)
}

func webStatusText(code int) string {
	switch code {
	case 200:
		return "OK"
	case 400:
		return "Bad Request"
	case 401:
		return "Unauthorized"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	case 413:
		return "Payload Too Large"
	case 429:
		return "Too Many Requests"
	case 431:
		return "Request Header Fields Too Large"
	case 500:
		return "Internal Server Error"
	case 501:
		return "Not Implemented"
	}
	return "Status"
}
