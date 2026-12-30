package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	crypt "github.com/sergeymakinen/go-crypt"
	_ "github.com/sergeymakinen/go-crypt/md5"
	_ "github.com/sergeymakinen/go-crypt/sha256"
	"github.com/sergeymakinen/go-crypt/sha512"
)

//go:embed webui
var webAssets embed.FS

const (
	webSessionTTL   = 12 * time.Hour
	webCookieName   = "mtunweb"
	webMaxBodyBytes = 1 << 16
)

var errBadPassword = errors.New("bad password")

// ---------------------------------------------------------------------------
// app
// ---------------------------------------------------------------------------

type execFunc func(ctx context.Context, name string, args ...string) (string, error)

type webApp struct {
	confPath   string
	shadowPath string
	leasesPath string
	arpPath    string

	run       execFunc
	now       func() time.Time
	fsUsage   func(path string) (fsUsageInfo, error)
	procFind  func(match func(argv []string) bool) (int, uint64, bool)
	httpGet   func(ctx context.Context, url string) (string, error)
	sessions  *webSessions
	fails     *loginFailures
	failDelay time.Duration

	reloadDelay time.Duration
	opMu        sync.Mutex

	cache *webCache

	cpuMu   sync.Mutex
	cpuPrev cpuSample
	cpuHave bool

	procMu   sync.Mutex
	procPrev procCPUSample
	procHave bool

	rates *rateSampler
}

func newWebApp() *webApp {
	a := &webApp{
		confPath:    "/etc/mtun.conf",
		shadowPath:  "/etc/shadow",
		leasesPath:  "/tmp/dhcp.leases",
		arpPath:     "/proc/net/arp",
		run:         execRun,
		now:         time.Now,
		fsUsage:     fsUsageKB,
		procFind:    findProcess,
		httpGet:     defaultHTTPGet,
		sessions:    newWebSessions(),
		fails:       newLoginFailures(),
		failDelay:   400 * time.Millisecond,
		reloadDelay: 1200 * time.Millisecond,
		cache:       newWebCache(),
	}
	a.rates = newRateSampler(a)
	return a
}

func execRun(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME=/root",
		"LC_ALL=C",
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := strings.TrimRight(buf.String(), "\r\n")
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return out, fmt.Errorf("%s 执行超时", name)
		}
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return out, fmt.Errorf("%s: %s", name, msg)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func readTextFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func parseKeyVal(data string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func readMeminfo() map[string]uint64 {
	out := map[string]uint64{}
	raw := readTextFile("/proc/meminfo")
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		out[strings.TrimSuffix(f[0], ":")] = v
	}
	return out
}

type cpuSample struct {
	total   uint64
	idle    uint64
	user    uint64 // user + nice
	sys     uint64
	iowait  uint64
	irq     uint64
	softirq uint64
}

// cpuBreakdown is the share of CPU time by category over the last sampling
// interval (percent of the whole machine; 100 = all cores busy).
type cpuBreakdown struct {
	UserPct    float64
	SysPct     float64
	SoftirqPct float64
	IrqPct     float64
	IowaitPct  float64
}

// readCPUSample parses the aggregate "cpu" line of /proc/stat.
func readCPUSample() (cpuSample, bool) {
	raw := readTextFile("/proc/stat")
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var total uint64
		for _, v := range f[1:] {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return cpuSample{}, false
			}
			total += n
		}
		num := func(i int) uint64 {
			if i < len(f) {
				n, _ := strconv.ParseUint(f[i], 10, 64)
				return n
			}
			return 0
		}
		// /proc/stat order: user nice system idle iowait irq softirq [steal ...]
		user := num(1) + num(2)
		idle, iowait := num(4), num(5)
		s := cpuSample{
			total:   total,
			idle:    idle + iowait,
			user:    user,
			sys:     num(3),
			iowait:  iowait,
			irq:     num(6),
			softirq: num(7),
		}
		return s, total > 0
	}
	return cpuSample{}, false
}

// cpuStats returns overall CPU utilisation and the per-category breakdown
// since the previous sample. The first call reports the average since boot.
func (a *webApp) cpuStats() (float64, cpuBreakdown) {
	cur, ok := readCPUSample()
	if !ok {
		return 0, cpuBreakdown{}
	}
	a.cpuMu.Lock()
	defer a.cpuMu.Unlock()

	var p float64
	var b cpuBreakdown
	havePrev := a.cpuHave && cur.total > a.cpuPrev.total
	prev := a.cpuPrev
	var dt uint64
	if havePrev {
		dt = cur.total - prev.total
	} else if cur.total > 0 {
		dt = cur.total
		prev = cpuSample{}
	}

	if dt > 0 {
		diff := func(c, pv uint64) uint64 {
			if c < pv {
				return 0
			}
			return c - pv
		}
		busy := diff(cur.total, prev.total) - diff(cur.idle, prev.idle)
		if busy <= dt {
			p = 100 * float64(busy) / float64(dt)
		}
		share := func(c, pv uint64) float64 {
			v := 100 * float64(diff(c, pv)) / float64(dt)
			if v < 0 {
				return 0
			}
			if v > 100 {
				return 100
			}
			return v
		}
		b = cpuBreakdown{
			UserPct:    share(cur.user, prev.user),
			SysPct:     share(cur.sys, prev.sys),
			SoftirqPct: share(cur.softirq, prev.softirq),
			IrqPct:     share(cur.irq, prev.irq),
			IowaitPct:  share(cur.iowait, prev.iowait),
		}
	}
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	a.cpuPrev = cur
	a.cpuHave = true
	return p, b
}

// clockTicksPerSec is Linux USER_HZ on the targets mtun runs on (100 on MIPS,
// x86, arm64). The web console only uses it to report the tunnel process CPU.
const clockTicksPerSec = 100

type procCPUSample struct {
	pid   int
	ticks uint64
	at    time.Time
}

// tunnelProcCPU returns the tunnel client's CPU usage as percent of one core
// over the interval since the previous sample.
func (a *webApp) tunnelProcCPU(pid int) float64 {
	if pid <= 0 {
		return 0
	}
	raw := readTextFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if i := strings.LastIndexByte(raw, ')'); i >= 0 && i+2 <= len(raw) {
		f := strings.Fields(raw[i+1:])
		// f[0] is field 3 (state); utime/stime are fields 14/15 -> f[11]/f[12]
		if len(f) >= 13 {
			u, err1 := strconv.ParseUint(f[11], 10, 64)
			s, err2 := strconv.ParseUint(f[12], 10, 64)
			if err1 == nil && err2 == nil {
				ticks := u + s
				now := a.now()
				a.procMu.Lock()
				pct := 0.0
				if a.procHave && a.procPrev.pid == pid && a.procPrev.ticks <= ticks {
					if secs := now.Sub(a.procPrev.at).Seconds(); secs > 0 {
						pct = 100 * float64(ticks-a.procPrev.ticks) / (float64(clockTicksPerSec) * secs)
					}
				}
				a.procPrev = procCPUSample{pid: pid, ticks: ticks, at: now}
				a.procHave = true
				a.procMu.Unlock()
				if pct < 0 {
					pct = 0
				}
				if pct > 100 {
					pct = 100
				}
				return pct
			}
		}
	}
	return 0
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

func atoiDefault(s string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return v
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func writeJSON(w *webResp, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(marshalJSON(v))
}

func writeErr(w *webResp, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSONBody(w *webResp, r *webReq, dst any) error {
	_ = w
	if len(r.body) == 0 {
		return errors.New("请求内容不是有效的 JSON")
	}
	if err := decodeJSON(r.body, dst); err != nil {
		return errors.New("请求内容不是有效的 JSON")
	}
	return nil
}

func remoteIP(remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return remote
	}
	return host
}

func (a *webApp) clientAllowed(remote string) bool {
	ip := net.ParseIP(remoteIP(remote))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// ---------------------------------------------------------------------------
// sessions / login throttling
// ---------------------------------------------------------------------------

type webSession struct {
	id      string
	csrf    string
	expires time.Time
}

type webSessions struct {
	mu sync.Mutex
	m  map[string]*webSession
}

func newWebSessions() *webSessions {
	return &webSessions{m: map[string]*webSession{}}
}

func (s *webSessions) create() *webSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.m {
		if now.After(v.expires) {
			delete(s.m, k)
		}
	}
	ss := &webSession{id: randomToken(), csrf: randomToken(), expires: now.Add(webSessionTTL)}
	s.m[ss.id] = ss
	return ss
}

func (s *webSessions) lookup(r *webReq) *webSession {
	id := r.Cookie(webCookieName)
	if id == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.m[id]
	if ss == nil {
		return nil
	}
	if time.Now().After(ss.expires) {
		delete(s.m, id)
		return nil
	}
	return ss
}

func (s *webSessions) touch(ss *webSession) {
	s.mu.Lock()
	ss.expires = time.Now().Add(webSessionTTL)
	s.mu.Unlock()
}

func (s *webSessions) drop(id string) {
	s.mu.Lock()
	delete(s.m, id)
	s.mu.Unlock()
}

func (s *webSessions) dropOthers(keepID string) {
	s.mu.Lock()
	for k := range s.m {
		if k != keepID {
			delete(s.m, k)
		}
	}
	s.mu.Unlock()
}

type failState struct {
	count int
	until time.Time
}

type loginFailures struct {
	mu sync.Mutex
	m  map[string]*failState
}

func newLoginFailures() *loginFailures {
	return &loginFailures{m: map[string]*failState{}}
}

func (f *loginFailures) blocked(key string) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.m[key]
	if st == nil {
		return 0
	}
	if d := time.Until(st.until); d > 0 {
		return d
	}
	return 0
}

func (f *loginFailures) fail(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.m[key]
	if st == nil {
		st = &failState{}
		f.m[key] = st
	}
	st.count++
	if st.count >= 5 {
		st.count = 0
		st.until = time.Now().Add(60 * time.Second)
	}
}

func (f *loginFailures) reset(key string) {
	f.mu.Lock()
	delete(f.m, key)
	f.mu.Unlock()
}

// ---------------------------------------------------------------------------
// password verification / shadow editing
// ---------------------------------------------------------------------------

func readShadowHash(path, user string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("无法读取密码文件")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Split(line, ":")
		if len(parts) >= 2 && parts[0] == user {
			h := strings.TrimSpace(parts[1])
			if h == "" || strings.HasPrefix(h, "!") || h == "*" {
				return "", errors.New("该账户未设置可用密码")
			}
			return h, nil
		}
	}
	return "", errors.New("未找到密码条目")
}

func (a *webApp) checkRootPassword(pw string) error {
	if pw == "" {
		return errBadPassword
	}
	hash, err := readShadowHash(a.shadowPath, "root")
	if err != nil {
		return err
	}
	if err := crypt.Check(hash, pw); err != nil {
		return errBadPassword
	}
	return nil
}

func (a *webApp) updateRootPassword(newPw string) error {
	raw, err := os.ReadFile(a.shadowPath)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	found := false
	for i, line := range lines {
		if !strings.HasPrefix(line, "root:") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 2 {
			continue
		}
		hash, err := sha512.NewHash(newPw, 5000)
		if err != nil {
			return err
		}
		parts[1] = hash
		lines[i] = strings.Join(parts, ":")
		found = true
		break
	}
	if !found {
		return errors.New("密码文件中没有 root 条目")
	}
	return atomicWriteFile(a.shadowPath, []byte(strings.Join(lines, "\n")), 0o600)
}

// ---------------------------------------------------------------------------
// /etc/mtun.conf
// ---------------------------------------------------------------------------

type tunConf struct {
	Server string
	Key    string
	Tun    string
	Addr   string
	MTU    string
	Mark   string
	LAN    string
}

func defaultTunConf() tunConf {
	return tunConf{Tun: "mtun0", Addr: "10.8.0.1/24", MTU: "1360", Mark: "0x66", LAN: "br-lan"}
}

func (c tunConf) normalized() tunConf {
	d := defaultTunConf()
	if strings.TrimSpace(c.Tun) == "" {
		c.Tun = d.Tun
	}
	if strings.TrimSpace(c.Addr) == "" {
		c.Addr = d.Addr
	}
	if strings.TrimSpace(c.MTU) == "" {
		c.MTU = d.MTU
	}
	if strings.TrimSpace(c.Mark) == "" {
		c.Mark = d.Mark
	}
	if strings.TrimSpace(c.LAN) == "" {
		c.LAN = d.LAN
	}
	return c
}

func (c tunConf) configured() bool {
	k := strings.TrimSpace(c.Key)
	s := strings.TrimSpace(c.Server)
	if k == "" || strings.Contains(k, "REPLACE") {
		return false
	}
	if s == "" || strings.Contains(s, "2001:db8") {
		return false
	}
	return true
}

func parseTunConf(data string) tunConf {
	c := defaultTunConf()
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
			v = v[1 : len(v)-1]
		}
		switch k {
		case "SERVER":
			c.Server = v
		case "KEY":
			c.Key = v
		case "TUN":
			c.Tun = v
		case "ADDR":
			c.Addr = v
		case "MTU":
			c.MTU = v
		case "MARK":
			c.Mark = v
		case "LAN":
			c.LAN = v
		}
	}
	return c.normalized()
}

func shSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func renderTunConf(c tunConf) string {
	var b strings.Builder
	b.WriteString("# /etc/mtun.conf - router side configuration\n")
	b.WriteString("# Managed by the mtun web console. Fill in SERVER and KEY (KEY comes from: mtun genkey)\n\n")
	fmt.Fprintf(&b, "SERVER=%s\n", shSingleQuote(c.Server))
	fmt.Fprintf(&b, "KEY=%s\n", shSingleQuote(c.Key))
	fmt.Fprintf(&b, "TUN=%s\n", shSingleQuote(c.Tun))
	fmt.Fprintf(&b, "ADDR=%s\n", shSingleQuote(c.Addr))
	fmt.Fprintf(&b, "MTU=%s\n", shSingleQuote(c.MTU))
	fmt.Fprintf(&b, "MARK=%s\n", shSingleQuote(c.Mark))
	fmt.Fprintf(&b, "LAN=%s\n", shSingleQuote(c.LAN))
	return b.String()
}

func (a *webApp) readTunConf() tunConf {
	raw, err := os.ReadFile(a.confPath)
	if err != nil {
		return defaultTunConf()
	}
	return parseTunConf(string(raw))
}

func (a *webApp) writeTunConf(c tunConf) error {
	return atomicWriteFile(a.confPath, []byte(renderTunConf(c)), 0o600)
}

type tunInput struct {
	Server string `json:"server"`
	Key    string `json:"key"`
	Tun    string `json:"tun"`
	Addr   string `json:"addr"`
	MTU    int    `json:"mtu"`
	Mark   string `json:"mark"`
	LAN    string `json:"lan"`
}

func isAlnum(c byte) bool {
	return 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9'
}

// validIfaceName implements ^[A-Za-z0-9][A-Za-z0-9_.-]{0,14}$
func validIfaceName(s string) bool {
	if len(s) < 1 || len(s) > 15 || !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !isAlnum(c) && c != '_' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// validHostname implements ^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$
func validHostname(s string) bool {
	if len(s) < 1 || len(s) > 63 || !isAlnum(s[0]) || !isAlnum(s[len(s)-1]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isAlnum(c) && c != '-' {
			return false
		}
	}
	return true
}

// validHostLike implements ^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$
func validHostLike(s string) bool {
	if len(s) < 1 || len(s) > 253 || !isAlnum(s[0]) || !isAlnum(s[len(s)-1]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isAlnum(c) && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func validateTunInput(in tunInput, cur tunConf) (tunConf, error) {
	out := defaultTunConf()

	server := strings.TrimSpace(in.Server)
	host, portStr, err := net.SplitHostPort(server)
	if err != nil || host == "" {
		return out, errors.New("SERVER 格式应为 [IPv6 地址]:端口，例如 [2001:db8::1]:8443")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return out, errors.New("SERVER 的端口必须是 1–65535 的数字")
	}
	if ip := net.ParseIP(host); ip == nil && !validHostLike(host) {
		return out, errors.New("SERVER 的主机名不合法")
	}
	out.Server = server

	key := strings.TrimSpace(in.Key)
	if key == "" {
		key = cur.Key
	}
	if key == "" {
		return out, errors.New("KEY 不能为空，请点击「生成」或填入与服务端一致的密钥")
	}
	rawKey, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(rawKey) != 32 {
		return out, errors.New("KEY 必须是 base64 编码的 32 字节密钥（可点击「生成」）")
	}
	out.Key = key

	out.Tun = strings.TrimSpace(in.Tun)
	if out.Tun == "" {
		out.Tun = cur.Tun
	}
	if !validIfaceName(out.Tun) {
		return out, errors.New("TUN 设备名只能包含字母、数字、点、下划线和连字符，长度 1–15")
	}
	out.LAN = strings.TrimSpace(in.LAN)
	if out.LAN == "" {
		out.LAN = cur.LAN
	}
	if !validIfaceName(out.LAN) {
		return out, errors.New("LAN 接口名只能包含字母、数字、点、下划线和连字符，长度 1–15")
	}

	out.Addr = strings.TrimSpace(in.Addr)
	if out.Addr == "" {
		out.Addr = cur.Addr
	}
	ip, ipnet, err := net.ParseCIDR(out.Addr)
	if err != nil || ip.To4() == nil {
		return out, errors.New("隧道内地址必须是 IPv4 CIDR，例如 10.8.0.1/24")
	}
	if ones, bits := ipnet.Mask.Size(); bits != 32 || ones < 1 || ones > 30 {
		return out, errors.New("隧道内地址的前缀长度需在 /1–/30 之间")
	}

	mtu := in.MTU
	if mtu == 0 {
		mtu = atoiDefault(cur.MTU, defaultMTU)
	}
	if mtu < 576 || mtu > 1400 {
		return out, errors.New("MTU 需在 576–1400 之间")
	}
	out.MTU = strconv.Itoa(mtu)

	markStr := strings.TrimSpace(in.Mark)
	if markStr == "" {
		markStr = cur.Mark
	}
	var markVal uint64
	lower := strings.ToLower(markStr)
	if strings.HasPrefix(lower, "0x") {
		markVal, err = strconv.ParseUint(lower[2:], 16, 32)
	} else {
		markVal, err = strconv.ParseUint(markStr, 10, 32)
	}
	if err != nil || markVal == 0 {
		return out, errors.New("SO_MARK 必须是 1 – 0xffffffff 之间的数值（如 0x66）")
	}
	out.Mark = fmt.Sprintf("0x%x", markVal)

	return out.normalized(), nil
}

// ---------------------------------------------------------------------------
// status data
// ---------------------------------------------------------------------------

type webSysStatus struct {
	Hostname      string  `json:"hostname"`
	Title         string  `json:"title"`
	Model         string  `json:"model"`
	Release       string  `json:"release"`
	Kernel        string  `json:"kernel"`
	Arch          string  `json:"arch"`
	UptimeSec     uint64  `json:"uptime_sec"`
	Time          string  `json:"time"`
	CPUPct        float64 `json:"cpu_pct"`
	CPUUserPct    float64 `json:"cpu_user_pct"`
	CPUSysPct     float64 `json:"cpu_sys_pct"`
	CPUSoftirqPct float64 `json:"cpu_softirq_pct"`
	CPUIrqPct     float64 `json:"cpu_irq_pct"`
	CPUIowaitPct  float64 `json:"cpu_iowait_pct"`
	CPUCores      int     `json:"cpu_cores"`
	Load1         float64 `json:"load1"`
	Load5         float64 `json:"load5"`
	Load15        float64 `json:"load15"`
	MemTotalKB    uint64  `json:"mem_total_kb"`
	MemAvailKB    uint64  `json:"mem_avail_kb"`
	MemUsedKB     uint64  `json:"mem_used_kb"`
	FlashTotalKB  uint64  `json:"flash_total_kb"`
	FlashUsedKB   uint64  `json:"flash_used_kb"`
	FlashAvailKB  uint64  `json:"flash_avail_kb"`
}

type webWANStatus struct {
	Proto    string   `json:"proto"`
	Device   string   `json:"device"`
	Up       bool     `json:"up"`
	IPv4     []string `json:"ipv4"`
	IPv6     []string `json:"ipv6"`
	Gateway  string   `json:"gateway"`
	Gateway6 string   `json:"gateway6"`
	DNS      []string `json:"dns"`
}

type webNetStatus struct {
	LANIP      string       `json:"lan_ip"`
	LANNetmask string       `json:"lan_netmask"`
	LANDevice  string       `json:"lan_device"`
	LANMAC     string       `json:"lan_mac"`
	WAN        webWANStatus `json:"wan"`
	WAN6       webWANStatus `json:"wan6"`
	DefaultV4  string       `json:"default_v4"`
	DefaultV6  string       `json:"default_v6"`
}

// webProcStats mirrors /tmp/mtun.stats, the tunnel process's own counters
// (written by the client/server every 5s). It lets the console distinguish
// "packet never reached the tunnel" from "packet was dropped inside mtun".
type webProcStats struct {
	Present          bool   `json:"present"`
	Role             string `json:"role"`
	PID              int    `json:"pid"`
	UptimeSec        uint64 `json:"uptime_sec"`
	TxPackets        uint64 `json:"tx_packets"`
	TxErrors         uint64 `json:"tx_errors"`
	KeepaliveTx      uint64 `json:"keepalive_tx"`
	RxPackets        uint64 `json:"rx_packets"`
	RxReplay         uint64 `json:"rx_replay"`
	RxAuthFail       uint64 `json:"rx_auth_fail"`
	RxNoSession      uint64 `json:"rx_no_session"`
	RxBad            uint64 `json:"rx_bad"`
	TunWriteErr      uint64 `json:"tun_write_err"`
	HandshakeOK      uint64 `json:"handshake_ok"`
	HandshakeTimeout uint64 `json:"handshake_timeout"`
	Updated          int64  `json:"updated"`
}

// webUDPStats carries kernel-side drop/error counters from /proc/net/snmp and
// /proc/net/softnet_stat (system-wide, since boot).
type webUDPStats struct {
	InDatagrams    uint64 `json:"in_datagrams"`
	OutDatagrams   uint64 `json:"out_datagrams"`
	InErrors       uint64 `json:"in_errors"`
	NoPorts        uint64 `json:"no_ports"`
	RcvbufErrors   uint64 `json:"rcvbuf_errors"`
	SndbufErrors   uint64 `json:"sndbuf_errors"`
	InCsumErrors   uint64 `json:"in_csum_errors"`
	SoftnetDropped uint64 `json:"softnet_dropped"`
}

type webTunStatus struct {
	Configured bool         `json:"configured"`
	Running    bool         `json:"running"`
	PID        int          `json:"pid"`
	RSSKB      uint64       `json:"rss_kb"`
	Server     string       `json:"server"`
	Tun        string       `json:"tun"`
	Addr       string       `json:"addr"`
	MTU        string       `json:"mtu"`
	Mark       string       `json:"mark"`
	LAN        string       `json:"lan"`
	KeySet     bool         `json:"key_set"`
	IfaceUp    bool         `json:"iface_up"`
	RxBytes    uint64       `json:"rx_bytes"`
	TxBytes    uint64       `json:"tx_bytes"`
	RxPackets  uint64       `json:"rx_packets"`
	TxPackets  uint64       `json:"tx_packets"`
	RxDropped  uint64       `json:"rx_dropped"`
	TxDropped  uint64       `json:"tx_dropped"`
	RxErrors   uint64       `json:"rx_errors"`
	TxErrors   uint64       `json:"tx_errors"`
	ProcCPUPct float64      `json:"proc_cpu_pct"`
	Proc       webProcStats `json:"proc"`
	UDP        webUDPStats  `json:"udp"`
	PolicyOK   bool         `json:"policy_ok"`
	RuleOK     bool         `json:"rule_ok"`
	UnderlayOK bool         `json:"underlay_ok"`
	LastLog    string       `json:"last_log"`
}

type webStatus struct {
	System  webSysStatus `json:"system"`
	Network webNetStatus `json:"network"`
	Tunnel  webTunStatus `json:"tunnel"`
}

func (a *webApp) uciGet(ctx context.Context, key string) string {
	out, err := a.cachedRun(ctx, cacheTTLConfig, "uci", "-q", "get", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (a *webApp) runS(ctx context.Context, name string, args ...string) string {
	out, err := a.run(ctx, name, args...)
	if err != nil {
		return ""
	}
	return out
}

func (a *webApp) readSysStatus() webSysStatus {
	var s webSysStatus
	s.Hostname = readTextFile("/proc/sys/kernel/hostname")
	if s.Hostname == "" {
		s.Hostname, _ = os.Hostname()
	}
	s.Model = readTextFile("/tmp/sysinfo/model")
	if s.Model == "" {
		s.Model = "HiWiFi HC5761"
	}
	rel := parseKeyVal(readTextFile("/etc/openwrt_release"))
	s.Release = rel["DISTRIB_DESCRIPTION"]
	if s.Release == "" {
		s.Release = "OpenWrt"
	}
	s.Arch = rel["DISTRIB_ARCH"]
	if s.Arch == "" {
		s.Arch = runtime.GOARCH
	}
	s.Kernel = readTextFile("/proc/sys/kernel/osrelease")

	if f := strings.Fields(readTextFile("/proc/uptime")); len(f) > 0 {
		if v, err := strconv.ParseFloat(f[0], 64); err == nil && v > 0 {
			s.UptimeSec = uint64(v)
		}
	}
	if f := strings.Fields(readTextFile("/proc/loadavg")); len(f) >= 3 {
		s.Load1, _ = strconv.ParseFloat(f[0], 64)
		s.Load5, _ = strconv.ParseFloat(f[1], 64)
		s.Load15, _ = strconv.ParseFloat(f[2], 64)
	}

	mem := readMeminfo()
	s.MemTotalKB = mem["MemTotal"]
	avail := mem["MemAvailable"]
	if avail == 0 {
		avail = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	s.MemAvailKB = avail
	if s.MemTotalKB >= avail {
		s.MemUsedKB = s.MemTotalKB - avail
	}

	fs, err := a.fsUsage("/overlay")
	if err != nil {
		fs, _ = a.fsUsage("/")
	}
	s.FlashTotalKB, s.FlashUsedKB, s.FlashAvailKB = fs.TotalKB, fs.UsedKB, fs.AvailKB

	var bd cpuBreakdown
	s.CPUPct, bd = a.cpuStats()
	s.CPUUserPct, s.CPUSysPct, s.CPUSoftirqPct = bd.UserPct, bd.SysPct, bd.SoftirqPct
	s.CPUIrqPct, s.CPUIowaitPct = bd.IrqPct, bd.IowaitPct
	s.CPUCores = runtime.NumCPU()
	s.Time = a.now().Format("2006-01-02 15:04:05")
	return s
}

func (a *webApp) ifaceStatus(ctx context.Context, name string) webWANStatus {
	st := webWANStatus{IPv4: []string{}, IPv6: []string{}, DNS: []string{}}
	out, err := a.cachedRun(ctx, cacheTTLDynamic, "ubus", "call", "network.interface."+name, "status")
	if err == nil {
		var u struct {
			Up       bool   `json:"up"`
			Proto    string `json:"proto"`
			Device   string `json:"device"`
			L3Device string `json:"l3_device"`
			V4       []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv4-address"`
			V6 []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv6-address"`
			Route []struct {
				Target  string `json:"target"`
				Mask    any    `json:"mask"`
				Nexthop string `json:"nexthop"`
			} `json:"route"`
			DNS []string `json:"dns-server"`
		}
		if decodeJSON([]byte(out), &u) == nil {
			st.Up = u.Up
			st.Proto = u.Proto
			st.Device = u.Device
			if st.Device == "" {
				st.Device = u.L3Device
			}
			for _, x := range u.V4 {
				st.IPv4 = append(st.IPv4, fmt.Sprintf("%s/%d", x.Address, x.Mask))
			}
			for _, x := range u.V6 {
				if ip := net.ParseIP(x.Address); ip != nil && ip.IsLinkLocalUnicast() {
					continue
				}
				st.IPv6 = append(st.IPv6, fmt.Sprintf("%s/%d", x.Address, x.Mask))
			}
			for _, r := range u.Route {
				m := strings.TrimSpace(fmt.Sprint(r.Mask))
				isDefault := (r.Target == "0.0.0.0" && m == "0") || (r.Target == "::" && m == "0")
				if !isDefault || r.Nexthop == "" {
					continue
				}
				if ip := net.ParseIP(r.Nexthop); ip != nil && ip.To4() == nil {
					if st.Gateway6 == "" {
						st.Gateway6 = r.Nexthop
					}
				} else if st.Gateway == "" {
					st.Gateway = r.Nexthop
				}
			}
			for _, d := range u.DNS {
				if d != "" {
					st.DNS = append(st.DNS, d)
				}
			}
		}
	}
	if st.Proto == "" {
		st.Proto = a.uciGet(ctx, "network."+name+".proto")
	}
	if st.Device == "" {
		st.Device = a.uciGet(ctx, "network."+name+".device")
	}
	if len(st.IPv4) == 0 && len(st.IPv6) == 0 && st.Device != "" {
		if ifi, err := net.InterfaceByName(st.Device); err == nil {
			if addrs, err := ifi.Addrs(); err == nil {
				for _, ad := range addrs {
					ipn, ok := ad.(*net.IPNet)
					if !ok {
						continue
					}
					if v4 := ipn.IP.To4(); v4 != nil {
						ones, _ := ipn.Mask.Size()
						st.IPv4 = append(st.IPv4, fmt.Sprintf("%s/%d", v4.String(), ones))
					} else if !ipn.IP.IsLinkLocalUnicast() && !ipn.IP.IsLoopback() {
						ones, _ := ipn.Mask.Size()
						st.IPv6 = append(st.IPv6, fmt.Sprintf("%s/%d", ipn.IP.String(), ones))
					}
				}
			}
		}
	}
	return st
}

func (a *webApp) lastTunnelLog(ctx context.Context) string {
	out, err := a.cachedRun(ctx, cacheTTLDynamic, "logread")
	if err != nil {
		return ""
	}
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.Contains(l, "web console listening") {
			continue
		}
		if strings.Contains(l, "mtun:") || strings.Contains(l, "mtun[") {
			return l
		}
	}
	return ""
}

func (a *webApp) readTunStatus(ctx context.Context) webTunStatus {
	conf := a.readTunConf()
	t := webTunStatus{
		Configured: conf.configured(),
		Server:     conf.Server,
		Tun:        conf.Tun,
		Addr:       conf.Addr,
		MTU:        conf.MTU,
		Mark:       conf.Mark,
		LAN:        conf.LAN,
		KeySet:     conf.Key != "",
	}
	if pid, rss, ok := a.procFind(func(argv []string) bool {
		if len(argv) < 2 || argv[1] != "client" {
			return false
		}
		return argv[0] == "mtun" || strings.HasSuffix(argv[0], "/mtun")
	}); ok {
		t.Running = true
		t.PID = pid
		t.RSSKB = rss
		t.ProcCPUPct = a.tunnelProcCPU(pid)
	}
	if ifi, err := net.InterfaceByName(conf.Tun); err == nil {
		t.IfaceUp = ifi.Flags&net.FlagUp != 0
		base := "/sys/class/net/" + conf.Tun + "/statistics/"
		t.RxBytes = readCounterFile(base + "rx_bytes")
		t.TxBytes = readCounterFile(base + "tx_bytes")
		t.RxPackets = readCounterFile(base + "rx_packets")
		t.TxPackets = readCounterFile(base + "tx_packets")
		t.RxDropped = readCounterFile(base + "rx_dropped")
		t.TxDropped = readCounterFile(base + "tx_dropped")
		t.RxErrors = readCounterFile(base + "rx_errors")
		t.TxErrors = readCounterFile(base + "tx_errors")
	}
	rules := a.cachedRunS(ctx, cacheTTLDynamic, "ip", "rule", "show")
	t.RuleOK = strings.Contains(rules, "lookup 200")
	t.UnderlayOK = strings.TrimSpace(a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-4", "route", "show", "table", "100", "default")) != ""
	t200 := a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-4", "route", "show", "table", "200", "default")
	t.PolicyOK = t.RuleOK && strings.Contains(t200, "dev "+conf.Tun)
	t.LastLog = a.lastTunnelLog(ctx)
	t.Proc = a.readProcStats()
	t.UDP = readUDPStats()
	return t
}

func readCounterFile(path string) uint64 {
	v, err := strconv.ParseUint(readTextFile(path), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseU64(s string) uint64 {
	v, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return v
}

// readProcStats parses statsPath written by the tunnel client/server process.
func (a *webApp) readProcStats() webProcStats {
	return parseProcStats(readTextFile(statsPath), a.now())
}

// parseProcStats decodes a stats snapshot. Snapshots older than three write
// intervals are treated as absent so a stopped tunnel doesn't keep showing
// stale counters.
func parseProcStats(raw string, now time.Time) webProcStats {
	kv := parseKeyVal(raw)
	var p webProcStats
	if len(kv) == 0 {
		return p
	}
	p.Role = kv["role"]
	p.PID = atoiDefault(kv["pid"], 0)
	updated := int64(parseU64(kv["updated"]))
	p.Updated = updated
	if updated == 0 || now.Unix()-updated > int64(3*statsInterval/time.Second) {
		return webProcStats{}
	}
	p.Present = true
	if started := parseU64(kv["started"]); started > 0 {
		if unix := now.Unix(); unix > int64(started) {
			p.UptimeSec = uint64(unix) - started
		}
	}
	p.TxPackets = parseU64(kv["tx_packets"])
	p.TxErrors = parseU64(kv["tx_errors"])
	p.KeepaliveTx = parseU64(kv["keepalive_tx"])
	p.RxPackets = parseU64(kv["rx_packets"])
	p.RxReplay = parseU64(kv["rx_replay"])
	p.RxAuthFail = parseU64(kv["rx_auth_fail"])
	p.RxNoSession = parseU64(kv["rx_no_session"])
	p.RxBad = parseU64(kv["rx_bad"])
	p.TunWriteErr = parseU64(kv["tun_write_err"])
	p.HandshakeOK = parseU64(kv["handshake_ok"])
	p.HandshakeTimeout = parseU64(kv["handshake_timeout"])
	return p
}

// readUDPStats parses the Udp rows of /proc/net/snmp (IPv4) and Udp6 entries
// of /proc/net/snmp6 (IPv6), combined, plus the softnet drop counter. The
// tunnel's outer socket is IPv6, so the Udp6 counters are the important ones.
// All values are system-wide and cumulative since boot.
func readUDPStats() webUDPStats {
	var u webUDPStats
	lines := strings.Split(readTextFile("/proc/net/snmp"), "\n")
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "Udp:") || !strings.HasPrefix(lines[i+1], "Udp:") {
			continue
		}
		hdr := strings.Fields(lines[i])
		val := strings.Fields(lines[i+1])
		m := map[string]uint64{}
		for j := 1; j < len(hdr) && j < len(val); j++ {
			if n, err := strconv.ParseUint(val[j], 10, 64); err == nil {
				m[hdr[j]] = n
			}
		}
		u.InDatagrams = m["InDatagrams"]
		u.OutDatagrams = m["OutDatagrams"]
		u.InErrors = m["InErrors"]
		u.NoPorts = m["NoPorts"]
		u.RcvbufErrors = m["RcvbufErrors"]
		u.SndbufErrors = m["SndbufErrors"]
		u.InCsumErrors = m["InCsumErrors"]
		break
	}
	for _, line := range strings.Split(readTextFile("/proc/net/snmp6"), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || !strings.HasPrefix(f[0], "Udp6") {
			continue
		}
		n, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "Udp6InDatagrams":
			u.InDatagrams += n
		case "Udp6OutDatagrams":
			u.OutDatagrams += n
		case "Udp6InErrors":
			u.InErrors += n
		case "Udp6NoPorts":
			u.NoPorts += n
		case "Udp6RcvbufErrors":
			u.RcvbufErrors += n
		case "Udp6SndbufErrors":
			u.SndbufErrors += n
		case "Udp6InCsumErrors":
			u.InCsumErrors += n
		}
	}
	for _, line := range strings.Split(readTextFile("/proc/net/softnet_stat"), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if n, err := strconv.ParseUint(f[1], 16, 64); err == nil {
			u.SoftnetDropped += n
		}
	}
	return u
}

const (
	brandTitleUCIKey   = "system.@system[0].ji2_title"
	defaultBrandTitle  = "JI2"
	maxBrandTitleRunes = 16
)

// normalizeBrandTitle collapses whitespace so the value fits the single-line
// header. An empty result means "fall back to the default brand".
func normalizeBrandTitle(raw string) (string, error) {
	title := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(title) > maxBrandTitleRunes {
		return "", fmt.Errorf("控制台名称最多 %d 个字符", maxBrandTitleRunes)
	}
	return title, nil
}

func (a *webApp) brandTitle(ctx context.Context) string {
	title := strings.Join(strings.Fields(a.uciGet(ctx, brandTitleUCIKey)), " ")
	if title == "" {
		return defaultBrandTitle
	}
	if r := []rune(title); len(r) > maxBrandTitleRunes {
		title = string(r[:maxBrandTitleRunes])
	}
	return title
}

func (a *webApp) handleBrandGet(w *webResp, r *webReq) {
	if !a.clientAllowed(r.RemoteAddr) {
		writeErr(w, statusForbidden, "仅允许从局域网访问")
		return
	}
	writeJSON(w, statusOK, map[string]any{"title": a.brandTitle(r.Context())})
}

func (a *webApp) handleBrandSave(w *webResp, r *webReq) {
	var in struct {
		Title string `json:"title"`
	}
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	title, err := normalizeBrandTitle(in.Title)
	if err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	ctx := r.Context()
	if title == "" {
		_, _ = a.run(ctx, "uci", "-q", "delete", brandTitleUCIKey)
	} else if err := a.uciSet(ctx, brandTitleUCIKey, title); err != nil {
		writeErr(w, statusInternalServerError, "保存控制台名称失败："+err.Error())
		return
	}
	if _, err := a.run(ctx, "uci", "commit", "system"); err != nil {
		writeErr(w, statusInternalServerError, "提交配置失败："+err.Error())
		return
	}
	a.cache.clear()
	if title == "" {
		title = defaultBrandTitle
	}
	writeJSON(w, statusOK, map[string]any{"ok": true, "title": title, "message": "控制台名称已保存"})
}

func (a *webApp) buildStatus(ctx context.Context) webStatus {
	var ws webStatus
	ws.System = a.readSysStatus()
	ws.System.Title = a.brandTitle(ctx)

	ws.Network.LANIP = a.uciGet(ctx, "network.lan.ipaddr")
	ws.Network.LANNetmask = a.uciGet(ctx, "network.lan.netmask")
	ws.Network.LANDevice = a.uciGet(ctx, "network.lan.device")
	if ws.Network.LANDevice == "" {
		ws.Network.LANDevice = "br-lan"
	}
	if ifi, err := net.InterfaceByName(ws.Network.LANDevice); err == nil {
		ws.Network.LANMAC = ifi.HardwareAddr.String()
	}
	ws.Network.WAN = a.ifaceStatus(ctx, "wan")
	ws.Network.WAN6 = a.ifaceStatus(ctx, "wan6")
	ws.Network.DefaultV4 = firstLine(a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-4", "route", "show", "default"))
	ws.Network.DefaultV6 = firstLine(a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-6", "route", "show", "default"))

	ws.Tunnel = a.readTunStatus(ctx)
	return ws
}

// ---------------------------------------------------------------------------
// login / auth handlers
// ---------------------------------------------------------------------------

func (a *webApp) handleAuth(w *webResp, r *webReq) {
	if !a.clientAllowed(r.RemoteAddr) {
		writeErr(w, statusForbidden, "仅允许从局域网访问")
		return
	}
	ss := a.sessions.lookup(r)
	if ss == nil {
		writeJSON(w, statusOK, map[string]any{"authed": false})
		return
	}
	writeJSON(w, statusOK, map[string]any{"authed": true, "csrf": ss.csrf})
}

func setSessionCookie(w *webResp, id string, maxAge int) {
	v := webCookieName + "=" + id + "; Path=/; HttpOnly; SameSite=Strict"
	if maxAge > 0 {
		v += "; Max-Age=" + strconv.Itoa(maxAge)
	} else {
		v += "; Max-Age=0"
	}
	w.Header().Set("Set-Cookie", v)
}

func (a *webApp) handleLogin(w *webResp, r *webReq) {
	if !a.clientAllowed(r.RemoteAddr) {
		writeErr(w, statusForbidden, "仅允许从局域网访问")
		return
	}
	key := remoteIP(r.RemoteAddr)
	if d := a.fails.blocked(key); d > 0 {
		writeErr(w, statusTooManyRequests, fmt.Sprintf("尝试次数过多，请 %d 秒后再试", int(d.Seconds())+1))
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	if err := a.checkRootPassword(in.Password); err != nil {
		a.fails.fail(key)
		if a.failDelay > 0 {
			time.Sleep(a.failDelay)
		}
		writeErr(w, statusUnauthorized, "密码不正确")
		return
	}
	a.fails.reset(key)
	ss := a.sessions.create()
	setSessionCookie(w, ss.id, int(webSessionTTL.Seconds()))
	writeJSON(w, statusOK, map[string]any{"ok": true, "csrf": ss.csrf})
}

func (a *webApp) handleLogout(w *webResp, r *webReq) {
	if ss := a.sessions.lookup(r); ss != nil {
		a.sessions.drop(ss.id)
	}
	setSessionCookie(w, "", -1)
	writeJSON(w, statusOK, map[string]any{"ok": true})
}

func (a *webApp) guard(h webHandler) webHandler {
	return func(w *webResp, r *webReq) {
		if !a.clientAllowed(r.RemoteAddr) {
			writeErr(w, statusForbidden, "仅允许从局域网访问")
			return
		}
		ss := a.sessions.lookup(r)
		if ss == nil {
			writeErr(w, statusUnauthorized, "未登录或会话已过期")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if r.header.Get("X-CSRF-Token") == "" || r.header.Get("X-CSRF-Token") != ss.csrf {
				writeErr(w, statusForbidden, "CSRF 校验失败，请刷新页面后重试")
				return
			}
		}
		a.sessions.touch(ss)
		h(w, r)
	}
}

// ---------------------------------------------------------------------------
// status / tunnel handlers
// ---------------------------------------------------------------------------

func (a *webApp) handleStatus(w *webResp, r *webReq) {
	writeJSON(w, statusOK, a.buildStatus(r.Context()))
}

// listNetInterfaces returns the non-loopback interface names for form pickers.
// /sys/class/net is preferred on OpenWrt (no netlink round trip); net.Interfaces
// is the fallback for other platforms and tests.
func listNetInterfaces() []string {
	names := make([]string, 0, 8)
	if entries, err := os.ReadDir("/sys/class/net"); err == nil {
		for _, e := range entries {
			if name := e.Name(); name != "lo" {
				names = append(names, name)
			}
		}
	} else if ifaces, err := net.Interfaces(); err == nil {
		for _, ifi := range ifaces {
			if ifi.Flags&net.FlagLoopback == 0 {
				names = append(names, ifi.Name)
			}
		}
	}
	sort.Strings(names)
	return names
}

func (a *webApp) handleTunnelGet(w *webResp, r *webReq) {
	conf := a.readTunConf()
	st := a.readTunStatus(r.Context())
	writeJSON(w, statusOK, map[string]any{
		"server":     conf.Server,
		"key":        conf.Key,
		"tun":        conf.Tun,
		"addr":       conf.Addr,
		"mtu":        atoiDefault(conf.MTU, defaultMTU),
		"mark":       conf.Mark,
		"lan":        conf.LAN,
		"interfaces": listNetInterfaces(),
		"configured": st.Configured,
		"running":    st.Running,
		"status":     st,
	})
}

func (a *webApp) handleTunnelSave(w *webResp, r *webReq) {
	var in tunInput
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	defer a.cache.clear()

	cur := a.readTunConf()
	conf, err := validateTunInput(in, cur)
	if err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	if err := a.writeTunConf(conf); err != nil {
		writeErr(w, statusInternalServerError, "写入 /etc/mtun.conf 失败："+err.Error())
		return
	}
	msg := "配置已保存"
	if !conf.configured() {
		msg = "配置已保存；SERVER 或 KEY 仍是占位值，隧道不会启动"
		writeJSON(w, statusOK, map[string]any{"ok": true, "message": msg, "restarted": false})
		return
	}
	out, err := a.run(r.Context(), "/etc/init.d/mtun", "restart")
	if err != nil {
		writeJSON(w, statusOK, map[string]any{
			"ok": true, "restarted": false,
			"message": "配置已保存，但重启隧道失败：" + err.Error(),
			"output":  out,
		})
		return
	}
	writeJSON(w, statusOK, map[string]any{"ok": true, "restarted": true, "message": "配置已保存，隧道已重启", "output": out})
}

type probeResult struct {
	ServerIP     string `json:"server_ip"`
	Route        string `json:"route"`
	EgressIP     string `json:"egress_ip"`
	EgressDirect bool   `json:"egress_direct"`
	PolicyOK     bool   `json:"policy_ok"`
	Error        string `json:"error,omitempty"`
}

var probeURLs = []string{
	"http://api.ipify.org",
	"http://ifconfig.me/ip",
	"http://icanhazip.com",
}

func (a *webApp) probeTunnel(ctx context.Context, conf tunConf) probeResult {
	var res probeResult
	host, _, err := net.SplitHostPort(conf.Server)
	if err != nil {
		res.Error = "SERVER 格式无效"
		return res
	}
	var chosen net.IP
	if ip := net.ParseIP(host); ip != nil {
		chosen = ip
	} else {
		addrs, err := lookupHostIPs(ctx, host)
		if err != nil || len(addrs) == 0 {
			res.Error = "无法解析服务器域名"
			return res
		}
		for _, ip := range addrs {
			if ip.To4() == nil {
				chosen = ip
				break
			}
		}
		if chosen == nil {
			chosen = addrs[0]
		}
	}
	res.ServerIP = chosen.String()

	fam := "-6"
	if chosen.To4() != nil {
		fam = "-4"
	}
	if out, err := a.run(ctx, "ip", fam, "route", "get", chosen.String()); err == nil {
		res.Route = firstLine(out)
	} else {
		res.Route = "查询失败：" + err.Error()
	}

	rules := a.runS(ctx, "ip", "rule", "show")
	t200 := a.runS(ctx, "ip", "-4", "route", "show", "table", "200", "default")
	res.PolicyOK = strings.Contains(rules, "lookup 200") && strings.Contains(t200, "dev "+conf.Tun)

	var lastErr string
	for _, u := range probeURLs {
		body, err := a.httpGet(ctx, u)
		if err == nil && net.ParseIP(strings.TrimSpace(body)) != nil {
			res.EgressIP = strings.TrimSpace(body)
			res.EgressDirect = !res.PolicyOK
			lastErr = ""
			break
		}
		if err != nil {
			lastErr = err.Error()
		} else {
			lastErr = "返回内容不是 IP"
		}
	}
	if res.EgressIP == "" && lastErr != "" {
		res.Error = "出口探测失败：" + lastErr
	}
	return res
}

func (a *webApp) handleTunnelAction(w *webResp, r *webReq) {
	var in struct {
		Action string `json:"action"`
	}
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	defer a.cache.clear()
	ctx := r.Context()
	switch in.Action {
	case "genkey":
		k := make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			writeErr(w, statusInternalServerError, "生成密钥失败")
			return
		}
		writeJSON(w, statusOK, map[string]any{"ok": true, "key": base64.StdEncoding.EncodeToString(k)})
	case "test":
		conf := a.readTunConf()
		if !conf.configured() {
			writeJSON(w, statusOK, probeResult{Error: "尚未配置有效的 SERVER / KEY"})
			return
		}
		writeJSON(w, statusOK, a.probeTunnel(ctx, conf))
	default:
		a.opMu.Lock()
		defer a.opMu.Unlock()
		var cmd []string
		var okMsg string
		switch in.Action {
		case "start", "restart":
			cmd = []string{"/etc/init.d/mtun", "restart"}
			okMsg = "已触发隧道重启"
		case "stop":
			cmd = []string{"/etc/init.d/mtun", "stop"}
			okMsg = "隧道已停止"
		case "netup":
			cmd = []string{"/usr/local/sbin/mtun-netup.sh", "once"}
			okMsg = "策略路由已重新应用"
		default:
			writeErr(w, statusBadRequest, "未知操作")
			return
		}
		out, err := a.run(ctx, cmd[0], cmd[1:]...)
		if err != nil {
			writeErr(w, statusInternalServerError, "执行失败："+err.Error())
			return
		}
		writeJSON(w, statusOK, map[string]any{"ok": true, "message": okMsg, "output": out})
	}
}

// ---------------------------------------------------------------------------
// network handlers
// ---------------------------------------------------------------------------

func (a *webApp) readDNSServers(ctx context.Context) []string {
	raw := a.uciGet(ctx, "dhcp.@dnsmasq[0].server")
	f := strings.Fields(raw)
	if f == nil {
		f = []string{}
	}
	return f
}

func (a *webApp) handleNetworkGet(w *webResp, r *webReq) {
	ctx := r.Context()
	lanIP := a.uciGet(ctx, "network.lan.ipaddr")
	if lanIP == "" {
		lanIP = "192.168.77.1"
	}
	lanMask := a.uciGet(ctx, "network.lan.netmask")
	if lanMask == "" {
		lanMask = "255.255.255.0"
	}
	lanDev := a.uciGet(ctx, "network.lan.device")
	if lanDev == "" {
		lanDev = "br-lan"
	}
	mac := ""
	if ifi, err := net.InterfaceByName(lanDev); err == nil {
		mac = ifi.HardwareAddr.String()
	}
	host := a.uciGet(ctx, "system.@system[0].hostname")
	if host == "" {
		host = "OpenWrt"
	}
	writeJSON(w, statusOK, map[string]any{
		"hostname":    host,
		"lan_ip":      lanIP,
		"lan_netmask": lanMask,
		"lan_device":  lanDev,
		"lan_mac":     mac,
		"dhcp_start":  atoiDefault(a.uciGet(ctx, "dhcp.lan.start"), 100),
		"dhcp_limit":  atoiDefault(a.uciGet(ctx, "dhcp.lan.limit"), 150),
		"dns_servers": a.readDNSServers(ctx),
		"wan":         a.ifaceStatus(ctx, "wan"),
		"wan6":        a.ifaceStatus(ctx, "wan6"),
		"default_v4":  firstLine(a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-4", "route", "show", "default")),
		"default_v6":  firstLine(a.cachedRunS(ctx, cacheTTLDynamic, "ip", "-6", "route", "show", "default")),
	})
}

type netInput struct {
	Hostname   string   `json:"hostname"`
	LANIP      string   `json:"lan_ip"`
	LANNetmask string   `json:"lan_netmask"`
	DHCPStart  int      `json:"dhcp_start"`
	DHCPLimit  int      `json:"dhcp_limit"`
	DNSServers []string `json:"dns_servers"`
}

func validateNetInput(in *netInput) error {
	in.Hostname = strings.TrimSpace(in.Hostname)
	in.LANIP = strings.TrimSpace(in.LANIP)
	in.LANNetmask = strings.TrimSpace(in.LANNetmask)
	if !validHostname(in.Hostname) {
		return errors.New("主机名只能包含字母、数字、连字符，长度 1–63，且不能以连字符开头或结尾")
	}
	ip := net.ParseIP(in.LANIP)
	if ip == nil || ip.To4() == nil {
		return errors.New("LAN IPv4 地址格式不正确")
	}
	ip4 := ip.To4()
	maskIP := net.ParseIP(in.LANNetmask)
	if maskIP == nil || maskIP.To4() == nil {
		return errors.New("子网掩码格式不正确，例如 255.255.255.0")
	}
	mask := net.IPMask(maskIP.To4())
	ones, bits := mask.Size()
	if bits != 32 || ones < 8 || ones > 30 {
		return errors.New("子网掩码需为连续的 /8–/30 掩码")
	}
	netIP := ip4.Mask(mask)
	bcast := make(net.IP, 4)
	for i := range ip4 {
		bcast[i] = ip4[i] | ^mask[i]
	}
	if ip4.Equal(netIP) || ip4.Equal(bcast) {
		return errors.New("LAN 地址不能是网段地址或广播地址")
	}
	if in.DHCPStart < 1 || in.DHCPStart > 250 {
		return errors.New("DHCP 起始地址需在 1–250 之间")
	}
	if in.DHCPLimit < 1 || in.DHCPLimit > 200 {
		return errors.New("DHCP 地址数量需在 1–200 之间")
	}
	if in.DHCPStart+in.DHCPLimit-1 > 254 {
		return errors.New("DHCP 地址池超出 /24 可用范围（起始 + 数量 - 1 不能大于 254）")
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(in.DNSServers))
	for _, s := range in.DNSServers {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		p := net.ParseIP(s)
		if p == nil || p.To4() == nil {
			return fmt.Errorf("上游 DNS「%s」不是合法的 IPv4 地址", s)
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		clean = append(clean, s)
	}
	if len(clean) == 0 {
		return errors.New("至少需要 1 个上游 DNS 服务器")
	}
	if len(clean) > 4 {
		return errors.New("上游 DNS 服务器最多 4 个")
	}
	in.DNSServers = clean
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *webApp) uciSet(ctx context.Context, key, val string) error {
	_, err := a.run(ctx, "uci", "set", key+"="+val)
	return err
}

func (a *webApp) handleNetworkSave(w *webResp, r *webReq) {
	var in netInput
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	if err := validateNetInput(&in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	defer a.cache.clear()
	ctx := r.Context()

	oldIP := a.uciGet(ctx, "network.lan.ipaddr")
	oldMask := a.uciGet(ctx, "network.lan.netmask")
	oldHost := a.uciGet(ctx, "system.@system[0].hostname")
	oldStart := atoiDefault(a.uciGet(ctx, "dhcp.lan.start"), 100)
	oldLimit := atoiDefault(a.uciGet(ctx, "dhcp.lan.limit"), 150)
	oldDNS := a.readDNSServers(ctx)

	changedLan := in.LANIP != oldIP || in.LANNetmask != oldMask
	changedDHCP := in.DHCPStart != oldStart || in.DHCPLimit != oldLimit
	changedDNS := !equalStrings(in.DNSServers, oldDNS)
	changedHost := in.Hostname != oldHost

	set := func(k, v string) bool {
		if err := a.uciSet(ctx, k, v); err != nil {
			writeErr(w, statusInternalServerError, fmt.Sprintf("写入 UCI 失败（%s）：%v", k, err))
			return false
		}
		return true
	}
	if changedHost && !set("system.@system[0].hostname", in.Hostname) {
		return
	}
	if changedLan {
		if !set("network.lan.ipaddr", in.LANIP) || !set("network.lan.netmask", in.LANNetmask) {
			return
		}
	}
	if changedDHCP {
		if !set("dhcp.lan.start", strconv.Itoa(in.DHCPStart)) || !set("dhcp.lan.limit", strconv.Itoa(in.DHCPLimit)) {
			return
		}
	}
	if changedDNS {
		_, _ = a.run(ctx, "uci", "-q", "delete", "dhcp.@dnsmasq[0].server")
		for _, s := range in.DNSServers {
			if _, err := a.run(ctx, "uci", "add_list", "dhcp.@dnsmasq[0].server="+s); err != nil {
				writeErr(w, statusInternalServerError, "写入 DNS 配置失败："+err.Error())
				return
			}
		}
	}
	for _, pkg := range []string{"system", "network", "dhcp"} {
		if _, err := a.run(ctx, "uci", "commit", pkg); err != nil {
			writeErr(w, statusInternalServerError, "提交配置失败："+err.Error())
			return
		}
	}

	if changedHost {
		_ = os.WriteFile("/proc/sys/kernel/hostname", []byte(in.Hostname+"\n"), 0o644)
	}

	resp := map[string]any{"ok": true, "lan_changed": changedLan}
	if changedLan {
		go func() {
			time.Sleep(a.reloadDelay)
			_, _ = a.run(context.Background(), "/sbin/reload_config")
		}()
		resp["message"] = "配置已保存。LAN 地址已变更，连接即将断开，请用新地址重新访问"
		writeJSON(w, statusOK, resp)
		return
	}
	if changedHost || changedDHCP || changedDNS {
		if out, err := a.run(ctx, "/sbin/reload_config"); err != nil {
			resp["message"] = "配置已保存，但应用时出错：" + err.Error()
			resp["output"] = out
		} else {
			resp["message"] = "配置已保存并应用"
		}
	} else {
		resp["message"] = "没有需要修改的内容"
	}
	writeJSON(w, statusOK, resp)
}

// ---------------------------------------------------------------------------
// clients / logs / system handlers
// ---------------------------------------------------------------------------

type clientRow struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	Online   bool   `json:"online"`
	Expires  int64  `json:"expires"`
	Iface    string `json:"iface"`
}

// lanClientScope 返回 LAN 接口名与 LAN IPv4 网段（来自 UCI）。
// /proc/net/arp 是全机邻居表，WAN 口（如 eth0.2）上的上级网络设备不能被当作局域网终端。
func (a *webApp) lanClientScope(ctx context.Context) (string, *net.IPNet) {
	dev := strings.TrimSpace(a.uciGet(ctx, "network.lan.device"))
	if dev == "" {
		dev = "br-lan"
	}
	ip := net.ParseIP(strings.TrimSpace(a.uciGet(ctx, "network.lan.ipaddr"))).To4()
	maskIP := net.ParseIP(strings.TrimSpace(a.uciGet(ctx, "network.lan.netmask"))).To4()
	if ip == nil || maskIP == nil {
		return dev, nil
	}
	mask := net.IPMask(maskIP)
	if ones, bits := mask.Size(); bits != 32 || ones == 0 {
		return dev, nil
	}
	return dev, &net.IPNet{IP: ip.Mask(mask), Mask: mask}
}

func (a *webApp) readClients(ctx context.Context) []clientRow {
	lanDev, lanNet := a.lanClientScope(ctx)
	inLAN := func(ip string) bool {
		if lanNet == nil {
			return true
		}
		parsed := net.ParseIP(ip).To4()
		return parsed != nil && lanNet.Contains(parsed)
	}
	leases := map[string]*clientRow{}
	if raw, err := os.ReadFile(a.leasesPath); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) < 4 {
				continue
			}
			if !inLAN(f[2]) {
				continue
			}
			exp, _ := strconv.ParseInt(f[0], 10, 64)
			host := f[3]
			if host == "*" {
				host = ""
			}
			r := &clientRow{Hostname: host, IP: f[2], MAC: strings.ToLower(f[1]), Expires: exp}
			leases[r.IP] = r
		}
	}
	rows := map[string]*clientRow{}
	for ip, r := range leases {
		rows[ip] = r
	}
	if raw, err := os.ReadFile(a.arpPath); err == nil {
		lines := strings.Split(string(raw), "\n")
		for i, line := range lines {
			if i == 0 {
				continue
			}
			f := strings.Fields(line)
			if len(f) < 6 {
				continue
			}
			ip, mac, flags, dev := f[0], strings.ToLower(f[3]), f[2], f[5]
			if dev != lanDev || !inLAN(ip) {
				continue
			}
			online := flags != "0x0"
			if r, ok := rows[ip]; ok {
				r.Online = online
				r.Iface = dev
				if r.MAC == "" {
					r.MAC = mac
				}
			} else {
				rows[ip] = &clientRow{IP: ip, MAC: mac, Online: online, Iface: dev}
			}
		}
	}
	out := make([]clientRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a4, b4 := net.ParseIP(out[i].IP).To4(), net.ParseIP(out[j].IP).To4()
		if a4 != nil && b4 != nil {
			return bytes.Compare(a4, b4) < 0
		}
		return out[i].IP < out[j].IP
	})
	return out
}

func (a *webApp) handleClients(w *webResp, r *webReq) {
	writeJSON(w, statusOK, map[string]any{"clients": a.readClients(r.Context())})
}

func (a *webApp) handleLogs(w *webResp, r *webReq) {
	lines := atoiDefault(r.Query("lines"), 200)
	if lines < 20 {
		lines = 20
	}
	if lines > 500 {
		lines = 500
	}
	filter := strings.ToLower(strings.TrimSpace(r.Query("q")))
	if len(filter) > 64 {
		filter = filter[:64]
	}
	out, err := a.run(r.Context(), "logread")
	if err != nil {
		writeErr(w, statusInternalServerError, "读取日志失败："+err.Error())
		return
	}
	all := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	matched := make([]string, 0, len(all))
	for _, l := range all {
		l = strings.TrimRight(l, "\r")
		if filter != "" && !strings.Contains(strings.ToLower(l), filter) {
			continue
		}
		matched = append(matched, l)
	}
	if len(matched) > lines {
		matched = matched[len(matched)-lines:]
	}
	writeJSON(w, statusOK, map[string]any{"lines": matched, "total": len(all), "shown": len(matched)})
}

func (a *webApp) handlePassword(w *webResp, r *webReq) {
	var in struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	if len(in.New) < 6 {
		writeErr(w, statusBadRequest, "新密码至少 6 位")
		return
	}
	if len(in.New) > 64 {
		writeErr(w, statusBadRequest, "新密码最多 64 位")
		return
	}
	if in.New == in.Old {
		writeErr(w, statusBadRequest, "新密码不能与当前密码相同")
		return
	}
	if err := a.checkRootPassword(in.Old); err != nil {
		if a.failDelay > 0 {
			time.Sleep(a.failDelay)
		}
		writeErr(w, statusBadRequest, "当前密码不正确")
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if err := a.updateRootPassword(in.New); err != nil {
		writeErr(w, statusInternalServerError, "修改密码失败："+err.Error())
		return
	}
	if ss := a.sessions.lookup(r); ss != nil {
		a.sessions.dropOthers(ss.id)
	}
	writeJSON(w, statusOK, map[string]any{"ok": true, "message": "密码已修改，SSH 与 Web 控制台都请使用新密码"})
}

func (a *webApp) handleSystemAction(w *webResp, r *webReq) {
	var in struct {
		Action string `json:"action"`
	}
	if err := readJSONBody(w, r, &in); err != nil {
		writeErr(w, statusBadRequest, err.Error())
		return
	}
	defer a.cache.clear()
	ctx := r.Context()
	switch in.Action {
	case "reboot":
		go func() {
			time.Sleep(1200 * time.Millisecond)
			_, _ = a.run(context.Background(), "/sbin/reboot")
		}()
		writeJSON(w, statusOK, map[string]any{"ok": true, "message": "设备正在重启，约 30 秒后可重新访问"})
		return
	case "restart_wan":
		a.opMu.Lock()
		defer a.opMu.Unlock()
		for _, c := range [][2]string{{"ifdown", "wan"}, {"ifdown", "wan6"}, {"ifup", "wan"}, {"ifup", "wan6"}} {
			_, _ = a.run(ctx, c[0], c[1])
		}
		writeJSON(w, statusOK, map[string]any{"ok": true, "message": "已触发 WAN 重连，几秒后刷新查看状态"})
		return
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	var cmd []string
	var okMsg string
	switch in.Action {
	case "reload_firewall":
		cmd = []string{"/etc/init.d/firewall", "reload"}
		okMsg = "防火墙已重载"
	case "restart_dnsmasq":
		cmd = []string{"/etc/init.d/dnsmasq", "restart"}
		okMsg = "dnsmasq 已重启"
	case "reload_network":
		cmd = []string{"/etc/init.d/network", "reload"}
		okMsg = "网络配置已重载"
	case "restart_mtun":
		cmd = []string{"/etc/init.d/mtun", "restart"}
		okMsg = "隧道服务已重启"
	default:
		writeErr(w, statusBadRequest, "未知操作")
		return
	}
	out, err := a.run(ctx, cmd[0], cmd[1:]...)
	if err != nil {
		writeErr(w, statusInternalServerError, "执行失败："+err.Error())
		return
	}
	writeJSON(w, statusOK, map[string]any{"ok": true, "message": okMsg, "output": out})
}

// ---------------------------------------------------------------------------
// static assets / routing / entry point
// ---------------------------------------------------------------------------

func (a *webApp) handleAsset(name, ctype string) webHandler {
	b, err := webAssets.ReadFile("webui/" + name)
	if err != nil {
		b = []byte("404 page not found\n")
		ctype = "text/plain; charset=utf-8"
	}
	return func(w *webResp, r *webReq) {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	}
}

func (a *webApp) routes() webHandler {
	mux := &webMux{}
	mux.handle("GET", "/", a.handleAsset("index.html", "text/html; charset=utf-8"))
	mux.handle("GET", "/app.css", a.handleAsset("app.css", "text/css; charset=utf-8"))
	mux.handle("GET", "/theme.js", a.handleAsset("theme.js", "application/javascript; charset=utf-8"))
	mux.handle("GET", "/app.js", a.handleAsset("app.js", "application/javascript; charset=utf-8"))
	mux.handle("GET", "/favicon.svg", a.handleAsset("favicon.svg", "image/svg+xml"))

	mux.handle("GET", "/api/auth", a.handleAuth)
	mux.handle("POST", "/api/login", a.handleLogin)
	mux.handle("POST", "/api/logout", a.guard(a.handleLogout))
	mux.handle("GET", "/api/brand", a.handleBrandGet)
	mux.handle("GET", "/api/status", a.guard(a.handleStatus))
	mux.handle("GET", "/api/rates", a.guard(a.handleRates))
	mux.handle("GET", "/api/tunnel", a.guard(a.handleTunnelGet))
	mux.handle("POST", "/api/tunnel", a.guard(a.handleTunnelSave))
	mux.handle("POST", "/api/tunnel/action", a.guard(a.handleTunnelAction))
	mux.handle("GET", "/api/network", a.guard(a.handleNetworkGet))
	mux.handle("POST", "/api/network", a.guard(a.handleNetworkSave))
	mux.handle("GET", "/api/wireless", a.guard(a.handleWirelessGet))
	mux.handle("POST", "/api/wireless", a.guard(a.handleWirelessSave))
	mux.handle("GET", "/api/clients", a.guard(a.handleClients))
	mux.handle("GET", "/api/logs", a.guard(a.handleLogs))
	mux.handle("POST", "/api/system/brand", a.guard(a.handleBrandSave))
	mux.handle("POST", "/api/system/password", a.guard(a.handlePassword))
	mux.handle("POST", "/api/system/action", a.guard(a.handleSystemAction))
	return mux.Serve
}

func runWeb(args []string) {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	listen := fs.String("listen", ":80", "listen address, e.g. :80 or 192.168.77.1:80")
	conf := fs.String("conf", "/etc/mtun.conf", "path to mtun.conf")
	shadow := fs.String("shadow", "/etc/shadow", "path to the shadow file used for login")
	_ = fs.Parse(args)

	a := newWebApp()
	a.confPath = *conf
	a.shadowPath = *shadow
	go a.rates.run()

	log.Printf("mtun: web console listening on %s", *listen)
	if err := serveWeb(*listen, a.routes()); err != nil {
		fatal(err)
	}
}
