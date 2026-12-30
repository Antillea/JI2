package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	crypt "github.com/sergeymakinen/go-crypt"
	"github.com/sergeymakinen/go-crypt/sha512"
)

var testKeyB64 = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

type fakeSys struct {
	mu       sync.Mutex
	calls    []string
	uci      map[string]string
	logs     string
	rules    string
	route100 string
	route200 string
	default4 string
	default6 string
}

func newFakeSys() *fakeSys {
	return &fakeSys{
		uci: map[string]string{
			"network.lan.ipaddr":         "192.168.77.1",
			"network.lan.netmask":        "255.255.255.0",
			"network.lan.device":         "br-lan",
			"network.wan.device":         "eth0.2",
			"network.wan.proto":          "dhcp",
			"system.@system[0].hostname": "mtun",
			"dhcp.lan.start":             "100",
			"dhcp.lan.limit":             "150",
			"dhcp.@dnsmasq[0].server":    "1.1.1.1 1.0.0.1",
		},
		logs: "Sun Dec 20 00:50:50 2026 user.notice mtun: KEY not set in /etc/mtun.conf, not starting\n" +
			"Sun Dec 20 00:50:55 2026 daemon.err dnsmasq[1]: failed to connect\n" +
			"Sun Dec 20 00:51:01 2026 user.notice mtun: session established with server [2400:cb00::1]:8443",
		rules:    "0:\tfrom all lookup local\n50:\tfrom all fwmark 0x66 lookup 100\n100:\tfrom all lookup 200\n32766:\tfrom all lookup main\n",
		route100: "default via 192.168.2.1 dev eth0.2\n",
		route200: "default dev mtun0 metric 10\n",
		default4: "default via 192.168.2.1 dev eth0.2\n",
		default6: "default from fe80::1 dev eth0.2 metric 512\n",
	}
}

func (f *fakeSys) run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	joined := name
	if len(args) > 0 {
		joined += " " + strings.Join(args, " ")
	}
	f.calls = append(f.calls, joined)

	switch name {
	case "uci":
		a := append([]string(nil), args...)
		if len(a) > 0 && a[0] == "-q" {
			a = a[1:]
		}
		if len(a) == 0 {
			return "", errors.New("uci: no args")
		}
		switch a[0] {
		case "get":
			v, ok := f.uci[a[1]]
			if !ok {
				return "", errors.New("uci: entry not found")
			}
			return v, nil
		case "set":
			k, v, _ := strings.Cut(a[1], "=")
			f.uci[k] = v
			return "", nil
		case "delete":
			delete(f.uci, a[1])
			return "", nil
		case "add_list":
			k, v, _ := strings.Cut(a[1], "=")
			if cur := f.uci[k]; cur != "" {
				f.uci[k] = cur + " " + v
			} else {
				f.uci[k] = v
			}
			return "", nil
		case "commit":
			return "", nil
		}
		return "", fmt.Errorf("uci: unsupported %v", a)
	case "ubus":
		if len(args) >= 2 {
			switch args[1] {
			case "network.interface.wan":
				return `{"up":true,"proto":"dhcp","device":"eth0.2","ipv4-address":[{"address":"192.168.2.100","mask":24}],"route":[{"target":"0.0.0.0","mask":0,"nexthop":"192.168.2.1"}],"dns-server":["192.168.2.1"]}`, nil
			case "network.interface.wan6":
				return `{"up":false,"proto":"dhcpv6","device":"eth0.2"}`, nil
			}
		}
		return "{}", nil
	case "ip":
		key := strings.Join(args, " ")
		switch key {
		case "rule show":
			return f.rules, nil
		case "-4 route show default":
			return f.default4, nil
		case "-6 route show default":
			return f.default6, nil
		case "-4 route show table 100 default":
			return f.route100, nil
		case "-4 route show table 200 default":
			return f.route200, nil
		}
		if len(args) >= 3 && args[1] == "route" && args[2] == "get" {
			if args[0] == "-6" {
				return "2400:cb00::1 from :: via fe80::1 dev eth0.2 src 2400:cb00::abcd pref medium", nil
			}
			return "203.0.113.9 via 10.8.0.2 dev mtun0 src 10.8.0.1", nil
		}
		return "", nil
	case "logread":
		return f.logs, nil
	case "/etc/init.d/mtun", "/etc/init.d/firewall", "/etc/init.d/dnsmasq", "/etc/init.d/network",
		"/usr/local/sbin/mtun-netup.sh", "/sbin/reload_config", "ifup", "ifdown":
		return "ok", nil
	}
	return "", nil
}

func (f *fakeSys) hasCall(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

func newTestWebApp(t *testing.T) (*webApp, *fakeSys, string) {
	t.Helper()
	dir := t.TempDir()
	fs := newFakeSys()
	a := newWebApp()
	a.confPath = filepath.Join(dir, "mtun.conf")
	a.shadowPath = filepath.Join(dir, "shadow")
	a.leasesPath = filepath.Join(dir, "dhcp.leases")
	a.arpPath = filepath.Join(dir, "arp")
	a.run = fs.run
	a.now = func() time.Time { return time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC) }
	a.fsUsage = func(string) (fsUsageInfo, error) {
		return fsUsageInfo{TotalKB: 10000, UsedKB: 2500, AvailKB: 7500}, nil
	}
	a.procFind = func(match func([]string) bool) (int, uint64, bool) {
		if match([]string{"/usr/bin/mtun", "client", "-s", "x"}) {
			return 4242, 3072, true
		}
		return 0, 0, false
	}
	a.httpGet = func(context.Context, string) (string, error) { return "203.0.113.9", nil }
	a.failDelay = 0
	a.reloadDelay = 0

	hash, err := sha512.NewHash("admin", 5000)
	if err != nil {
		t.Fatal(err)
	}
	shadow := "root:" + hash + ":0:0:99999:7:::\ndaemon:*:0:0:99999:7:::\n"
	if err := os.WriteFile(a.shadowPath, []byte(shadow), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := tunConf{Server: "[2400:cb00::1]:8443", Key: testKeyB64, Tun: "mtun0", Addr: "10.8.0.1/24", MTU: "1360", Mark: "0x66", LAN: "br-lan"}
	if err := a.writeTunConf(conf); err != nil {
		t.Fatal(err)
	}
	return a, fs, dir
}

type webClient struct {
	t    *testing.T
	c    *http.Client
	base string
	csrf string
}

func newTestServer(t *testing.T, h webHandler) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() { _ = serveWebListener(ln, h) }()
	return "http://" + ln.Addr().String()
}

func newWebClient(t *testing.T, h webHandler) *webClient {
	t.Helper()
	base := newTestServer(t, h)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &webClient{t: t, c: &http.Client{Jar: jar, Timeout: 10 * time.Second}, base: base}
}

func (wc *webClient) do(method, path string, body any, withCSRF bool) (int, map[string]any) {
	wc.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			wc.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, wc.base+path, rd)
	if err != nil {
		wc.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if withCSRF {
		req.Header.Set("X-CSRF-Token", wc.csrf)
	}
	resp, err := wc.c.Do(req)
	if err != nil {
		wc.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return resp.StatusCode, m
}

func (wc *webClient) login(pw string) {
	wc.t.Helper()
	code, m := wc.do("POST", "/api/login", map[string]any{"password": pw}, false)
	if code != http.StatusOK {
		wc.t.Fatalf("login failed: %d %v", code, m)
	}
	wc.csrf, _ = m["csrf"].(string)
	if wc.csrf == "" {
		wc.t.Fatalf("login response has no csrf: %v", m)
	}
}

func checkPerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != want {
		t.Fatalf("%s perm = %o, want %o", path, st.Mode().Perm(), want)
	}
}

func TestWebTunnelConfigValidation(t *testing.T) {
	cur := tunConf{Server: "[2400:cb00::1]:8443", Key: testKeyB64, Tun: "mtun0", Addr: "10.8.0.1/24", MTU: "1360", Mark: "0x66", LAN: "br-lan"}
	good := tunInput{Server: "[2400:cb00::1]:8443", Key: testKeyB64, Tun: "mtun0", Addr: "10.8.0.1/24", MTU: 1360, Mark: "0x66", LAN: "br-lan"}

	cfg, err := validateTunInput(good, cur)
	if err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	if cfg.Server != good.Server || cfg.Key != testKeyB64 || cfg.Mark != "0x66" || cfg.MTU != "1360" {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}

	in := good
	in.Key = ""
	cfg, err = validateTunInput(in, cur)
	if err != nil || cfg.Key != testKeyB64 {
		t.Fatalf("empty key should keep existing: err=%v cfg=%+v", err, cfg)
	}

	in = good
	in.Mark = "102"
	cfg, err = validateTunInput(in, cur)
	if err != nil || cfg.Mark != "0x66" {
		t.Fatalf("mark normalise: err=%v mark=%q", err, cfg.Mark)
	}

	bad := []struct {
		name string
		mod  func(*tunInput)
	}{
		{"server no brackets", func(i *tunInput) { i.Server = "2400:cb00::1:8443" }},
		{"server bad port", func(i *tunInput) { i.Server = "[2400:cb00::1]:99999" }},
		{"server empty host", func(i *tunInput) { i.Server = ":8443" }},
		{"key short", func(i *tunInput) { i.Key = "YWJj" }},
		{"tun bad name", func(i *tunInput) { i.Tun = "bad/name" }},
		{"addr v6", func(i *tunInput) { i.Addr = "fd00::1/64" }},
		{"addr prefix", func(i *tunInput) { i.Addr = "10.8.0.1/31" }},
		{"mtu low", func(i *tunInput) { i.MTU = 500 }},
		{"mtu high", func(i *tunInput) { i.MTU = 1500 }},
		{"mark zero", func(i *tunInput) { i.Mark = "0x0" }},
		{"mark junk", func(i *tunInput) { i.Mark = "zzz" }},
	}
	for _, tc := range bad {
		in := good
		tc.mod(&in)
		if _, err := validateTunInput(in, cur); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestWebTunnelConfFileRoundTrip(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	checkPerm(t, a.confPath, 0o600)
	got := a.readTunConf()
	if got.Server != "[2400:cb00::1]:8443" || got.Key != testKeyB64 || got.Tun != "mtun0" ||
		got.Addr != "10.8.0.1/24" || got.MTU != "1360" || got.Mark != "0x66" || got.LAN != "br-lan" {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
	if !got.configured() {
		t.Fatal("config with real server/key should be configured")
	}
	// placeholder values must not count as configured
	if (tunConf{Server: "[2001:db8::1]:8443", Key: "REPLACE-WITH-OUTPUT-OF-mtun-genkey"}).configured() {
		t.Fatal("placeholder config must not be configured")
	}
}

func TestWebLoginStatusAndActions(t *testing.T) {
	a, fs, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())

	code, m := wc.do("GET", "/api/auth", nil, false)
	if code != http.StatusOK || m["authed"] != false {
		t.Fatalf("initial auth: %d %v", code, m)
	}
	if code, _ = wc.do("GET", "/api/status", nil, false); code != http.StatusUnauthorized {
		t.Fatalf("status without login: %d", code)
	}
	if code, _ = wc.do("POST", "/api/login", map[string]any{"password": "wrong"}, false); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}

	wc.login("admin")

	code, m = wc.do("GET", "/api/status", nil, false)
	if code != http.StatusOK {
		t.Fatalf("status: %d %v", code, m)
	}
	sys := m["system"].(map[string]any)
	if sys["flash_total_kb"].(float64) != 10000 || sys["flash_used_kb"].(float64) != 2500 {
		t.Fatalf("system fs fields: %v", sys)
	}
	netw := m["network"].(map[string]any)
	wan := netw["wan"].(map[string]any)
	ips := wan["ipv4"].([]any)
	if len(ips) != 1 || ips[0] != "192.168.2.100/24" {
		t.Fatalf("wan ipv4: %v", ips)
	}
	if netw["lan_ip"] != "192.168.77.1" || netw["default_v4"] != "default via 192.168.2.1 dev eth0.2" {
		t.Fatalf("network: %v", netw)
	}
	tun := m["tunnel"].(map[string]any)
	if tun["configured"] != true || tun["running"] != true || tun["policy_ok"] != true || tun["underlay_ok"] != true {
		t.Fatalf("tunnel: %v", tun)
	}
	if tun["pid"].(float64) != 4242 || tun["rss_kb"].(float64) != 3072 {
		t.Fatalf("tunnel proc: %v", tun)
	}
	if !strings.Contains(tun["last_log"].(string), "session established") {
		t.Fatalf("last_log: %v", tun["last_log"])
	}

	// CSRF enforcement
	if code, _ = wc.do("POST", "/api/tunnel/action", map[string]any{"action": "genkey"}, false); code != http.StatusForbidden {
		t.Fatalf("missing csrf: %d", code)
	}
	code, m = wc.do("POST", "/api/tunnel/action", map[string]any{"action": "genkey"}, true)
	if code != http.StatusOK {
		t.Fatalf("genkey: %d %v", code, m)
	}
	raw, err := base64.StdEncoding.DecodeString(m["key"].(string))
	if err != nil || len(raw) != 32 {
		t.Fatalf("genkey returned bad key: %v len=%d", err, len(raw))
	}

	// tunnel probe
	code, m = wc.do("POST", "/api/tunnel/action", map[string]any{"action": "test"}, true)
	if code != http.StatusOK {
		t.Fatalf("probe: %d %v", code, m)
	}
	if m["server_ip"] != "2400:cb00::1" || m["egress_ip"] != "203.0.113.9" || m["egress_direct"] != false || m["policy_ok"] != true {
		t.Fatalf("probe result: %v", m)
	}

	// system action
	code, m = wc.do("POST", "/api/system/action", map[string]any{"action": "reload_firewall"}, true)
	if code != http.StatusOK || !fs.hasCall("/etc/init.d/firewall reload") {
		t.Fatalf("reload_firewall: %d %v", code, m)
	}

	// logout kills the session
	if code, _ = wc.do("POST", "/api/logout", map[string]any{}, true); code != http.StatusOK {
		t.Fatalf("logout: %d", code)
	}
	if code, _ = wc.do("GET", "/api/status", nil, false); code != http.StatusUnauthorized {
		t.Fatalf("status after logout: %d", code)
	}
}

func TestWebTunnelSaveRestartsService(t *testing.T) {
	a, fs, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())
	wc.login("admin")

	body := map[string]any{
		"server": "[2400:cb00::2]:9443",
		"key":    testKeyB64,
		"tun":    "mtun0",
		"addr":   "10.8.0.1/24",
		"mtu":    1380,
		"mark":   "0x77",
		"lan":    "br-lan",
	}
	code, m := wc.do("POST", "/api/tunnel", body, true)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("save: %d %v", code, m)
	}
	if !fs.hasCall("/etc/init.d/mtun restart") {
		t.Fatalf("service not restarted: %v", fs.calls)
	}
	saved := a.readTunConf()
	if saved.Server != "[2400:cb00::2]:9443" || saved.MTU != "1380" || saved.Mark != "0x77" {
		t.Fatalf("saved conf: %+v", saved)
	}

	// invalid input must not touch the file
	body["server"] = "not-a-host-port"
	code, m = wc.do("POST", "/api/tunnel", body, true)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid save: %d %v", code, m)
	}
	if a.readTunConf().Server != "[2400:cb00::2]:9443" {
		t.Fatalf("invalid save modified conf: %+v", a.readTunConf())
	}

	// GET returns current values
	code, m = wc.do("GET", "/api/tunnel", nil, false)
	if code != http.StatusOK || m["server"] != "[2400:cb00::2]:9443" || m["mtu"].(float64) != 1380 {
		t.Fatalf("get tunnel: %d %v", code, m)
	}
	if _, ok := m["interfaces"].([]any); !ok {
		t.Fatalf("get tunnel missing interfaces list: %v", m)
	}
}

func TestListNetInterfaces(t *testing.T) {
	names := listNetInterfaces()
	for _, n := range names {
		if n == "" || n == "lo" {
			t.Fatalf("unexpected interface %q in %v", n, names)
		}
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("interfaces not sorted: %v", names)
	}
}

func TestWebPasswordChange(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())
	wc2 := newWebClient(t, a.routes())
	wc.login("admin")
	wc2.login("admin")

	if code, _ := wc.do("POST", "/api/system/password", map[string]any{"old": "nope", "new": "newpass123"}, true); code != http.StatusBadRequest {
		t.Fatalf("wrong old password: %d", code)
	}
	if code, _ := wc.do("POST", "/api/system/password", map[string]any{"old": "admin", "new": "123"}, true); code != http.StatusBadRequest {
		t.Fatalf("short new password: %d", code)
	}
	code, m := wc.do("POST", "/api/system/password", map[string]any{"old": "admin", "new": "newpass123"}, true)
	if code != http.StatusOK {
		t.Fatalf("change password: %d %v", code, m)
	}
	checkPerm(t, a.shadowPath, 0o600)

	raw, err := os.ReadFile(a.shadowPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "root:$6$") || !strings.Contains(string(raw), "daemon:*:0:0:99999:7:::") {
		t.Fatalf("shadow malformed: %q", raw)
	}
	hash, err := readShadowHash(a.shadowPath, "root")
	if err != nil {
		t.Fatal(err)
	}
	if err := crypt.Check(hash, "newpass123"); err != nil {
		t.Fatalf("new hash does not verify: %v", err)
	}
	if err := crypt.Check(hash, "admin"); err == nil {
		t.Fatal("old password still verifies")
	}

	// other sessions are invalidated, current one survives
	if code, _ := wc2.do("GET", "/api/status", nil, false); code != http.StatusUnauthorized {
		t.Fatalf("second session should be dropped: %d", code)
	}
	if code, _ := wc.do("GET", "/api/status", nil, false); code != http.StatusOK {
		t.Fatalf("current session should survive: %d", code)
	}

	// old password rejected at login, new password accepted
	wc3 := newWebClient(t, a.routes())
	if code, _ := wc3.do("POST", "/api/login", map[string]any{"password": "admin"}, false); code != http.StatusUnauthorized {
		t.Fatalf("old password login: %d", code)
	}
	wc3.login("newpass123")
}

func TestWebNetworkValidation(t *testing.T) {
	base := netInput{Hostname: "mtun", LANIP: "192.168.77.1", LANNetmask: "255.255.255.0", DHCPStart: 100, DHCPLimit: 150, DNSServers: []string{"1.1.1.1", "1.0.0.1"}}
	cp := func() netInput {
		c := base
		c.DNSServers = append([]string(nil), base.DNSServers...)
		return c
	}
	valid := cp()
	if err := validateNetInput(&valid); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	cases := []struct {
		name string
		mod  func(*netInput)
	}{
		{"bad hostname", func(i *netInput) { i.Hostname = "-bad" }},
		{"bad ip", func(i *netInput) { i.LANIP = "300.1.1.1" }},
		{"bad mask", func(i *netInput) { i.LANNetmask = "255.0.255.0" }},
		{"network ip", func(i *netInput) { i.LANIP = "192.168.77.0" }},
		{"broadcast ip", func(i *netInput) { i.LANIP = "192.168.77.255" }},
		{"dhcp start 0", func(i *netInput) { i.DHCPStart = 0 }},
		{"dhcp overflow", func(i *netInput) { i.DHCPStart = 200; i.DHCPLimit = 100 }},
		{"dns v6", func(i *netInput) { i.DNSServers = []string{"2606:4700:4700::1111"} }},
		{"dns empty", func(i *netInput) { i.DNSServers = []string{" "} }},
		{"dns too many", func(i *netInput) { i.DNSServers = []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9"} }},
	}
	for _, tc := range cases {
		in := cp()
		tc.mod(&in)
		if err := validateNetInput(&in); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestWebNetworkSave(t *testing.T) {
	a, fs, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())
	wc.login("admin")

	body := map[string]any{
		"hostname": "mtun-gw", "lan_ip": "192.168.77.1", "lan_netmask": "255.255.255.0",
		"dhcp_start": 100, "dhcp_limit": 120, "dns_servers": []string{"9.9.9.9", "1.1.1.1"},
	}
	code, m := wc.do("POST", "/api/network", body, true)
	if code != http.StatusOK {
		t.Fatalf("save network: %d %v", code, m)
	}
	if m["lan_changed"] != false {
		t.Fatalf("lan_changed: %v", m)
	}
	fs.mu.Lock()
	if fs.uci["system.@system[0].hostname"] != "mtun-gw" || fs.uci["dhcp.lan.limit"] != "120" || fs.uci["dhcp.@dnsmasq[0].server"] != "9.9.9.9 1.1.1.1" {
		t.Fatalf("uci state after save: %v", fs.uci)
	}
	fs.mu.Unlock()
	for _, want := range []string{"uci commit system", "uci commit network", "uci commit dhcp", "/sbin/reload_config"} {
		if !fs.hasCall(want) {
			t.Fatalf("missing call %q in %v", want, fs.calls)
		}
	}

	// LAN change is applied asynchronously
	body["lan_ip"] = "192.168.88.1"
	code, m = wc.do("POST", "/api/network", body, true)
	if code != http.StatusOK || m["lan_changed"] != true {
		t.Fatalf("lan save: %d %v", code, m)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		fs.mu.Lock()
		ip := fs.uci["network.lan.ipaddr"]
		fs.mu.Unlock()
		if ip == "192.168.88.1" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lan ip not saved: %q", ip)
		}
		time.Sleep(10 * time.Millisecond)
	}

	code, m = wc.do("GET", "/api/network", nil, false)
	if code != http.StatusOK || m["lan_ip"] != "192.168.88.1" || m["hostname"] != "mtun-gw" {
		t.Fatalf("get network: %d %v", code, m)
	}
	dns, _ := m["dns_servers"].([]any)
	if len(dns) != 2 || dns[0] != "9.9.9.9" {
		t.Fatalf("dns_servers: %v", m["dns_servers"])
	}
}

func TestWebClientsAndLogs(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	leases := "1797742271 10:ff:e0:7a:f2:d4 192.168.77.183 DESKTOP-A 01:10:ff:e0:7a:f2:d4\n" +
		"1797742272 aa:bb:cc:dd:ee:ff 192.168.77.120 * *\n" +
		"1797742273 bb:bb:cc:dd:ee:ff 192.168.2.99 STRAY *\n"
	arp := "IP address       HW type     Flags       HW address            Mask     Device\n" +
		"192.168.77.183   0x1         0x2         10:ff:e0:7a:f2:d4     *        br-lan\n" +
		"192.168.77.120   0x1         0x0         aa:bb:cc:dd:ee:ff     *        br-lan\n" +
		"192.168.77.50    0x1         0x2         11:22:33:44:55:66     *        br-lan\n" +
		"192.168.2.1      0x1         0x2         e0:ef:02:55:53:4c     *        eth0.2\n" +
		"192.168.2.179    0x1         0x2         32:45:ac:9f:bc:ed     *        eth0.2\n" +
		"192.168.2.187    0x1         0x2         9c:b6:d0:06:86:13     *        eth0.2\n" +
		"10.0.0.9         0x1         0x2         22:33:44:55:66:77     *        br-lan\n"
	if err := os.WriteFile(a.leasesPath, []byte(leases), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.arpPath, []byte(arp), 0o600); err != nil {
		t.Fatal(err)
	}

	wc := newWebClient(t, a.routes())
	wc.login("admin")

	code, m := wc.do("GET", "/api/clients", nil, false)
	if code != http.StatusOK {
		t.Fatalf("clients: %d %v", code, m)
	}
	list := m["clients"].([]any)
	if len(list) != 3 {
		t.Fatalf("clients len = %d: %v", len(list), list)
	}
	first := list[0].(map[string]any)
	if first["ip"] != "192.168.77.50" || first["online"] != true || first["hostname"] != "" {
		t.Fatalf("first client: %v", first)
	}
	second := list[1].(map[string]any)
	if second["ip"] != "192.168.77.120" || second["online"] != false {
		t.Fatalf("second client: %v", second)
	}
	third := list[2].(map[string]any)
	if third["hostname"] != "DESKTOP-A" || third["online"] != true || third["expires"].(float64) != 1797742271 {
		t.Fatalf("third client: %v", third)
	}

	code, m = wc.do("GET", "/api/logs?lines=2&q=mtun", nil, false)
	if code != http.StatusOK {
		t.Fatalf("logs: %d %v", code, m)
	}
	lines := m["lines"].([]any)
	if len(lines) != 2 {
		t.Fatalf("logs len = %d: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0].(string), "KEY not set") || !strings.Contains(lines[1].(string), "session established") {
		t.Fatalf("logs content: %v", lines)
	}
	if m["total"].(float64) != 3 {
		t.Fatalf("logs total: %v", m["total"])
	}
}

func TestWebStaticAssetsAndHeaders(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	base := newTestServer(t, a.routes())

	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("index status: %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security headers: %v", resp.Header)
	}
	body, _ := io.ReadAll(resp.Body)
	index := string(body)
	if !strings.Contains(index, "JI2 · 网关管理") || !strings.Contains(index, `<div id="root">`) {
		t.Fatal("index.html content missing expected title/root")
	}
	// the production shell must stay CSP-clean: every script/style is external
	// and only the five allowlisted assets are referenced.
	if strings.Contains(index, "<style") || strings.Contains(index, "javascript:") {
		t.Fatal("index.html must not inline styles or javascript: URLs")
	}
	for _, bad := range []string{"http://", "https://", "//cdn"} {
		if strings.Contains(index, bad) {
			t.Fatalf("index.html references remote resource %q", bad)
		}
	}
	for _, want := range []string{`href="/app.css"`, `src="/theme.js"`, `src="/app.js"`, `href="/favicon.svg"`} {
		if !strings.Contains(index, want) {
			t.Fatalf("index.html missing asset reference %s", want)
		}
	}
	for _, p := range []string{"/app.css", "/theme.js", "/app.js", "/favicon.svg"} {
		r, err := http.Get(base + p)
		if err != nil {
			t.Fatal(err)
		}
		asset, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", p, r.StatusCode)
		}
		if len(asset) == 0 {
			t.Fatalf("%s is empty", p)
		}
		if p == "/app.js" || p == "/app.css" {
			text := string(asset)
			// production bundle: no preview fixture, no remote asset, no Node runtime
			for _, bad := range []string{"198.51.100.9", "MockApi", "previewRates", "DEMO-ONLY-DO-NOT-USE",
				"fonts.googleapis", "unpkg.com", "jsdelivr", "process.binding", "XMLHttpRequest", "WebSocket"} {
				if strings.Contains(text, bad) {
					t.Fatalf("%s contains forbidden token %q", p, bad)
				}
			}
			for _, u := range []string{"http://", "https://"} {
				for i := 0; ; {
					j := strings.Index(text[i:], u)
					if j < 0 {
						break
					}
					i += j
					rest := text[i:]
					if !strings.HasPrefix(rest, "http://www.w3.org/") && !strings.HasPrefix(rest, "https://www.w3.org/") &&
						!strings.HasPrefix(rest, "https://tailwindcss.com") {
						t.Fatalf("%s references remote URL %q", p, rest[:min(60, len(rest))])
					}
					i += len(u)
				}
			}
		}
	}
	r, err := http.Get(base + "/does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown path status = %d", r.StatusCode)
	}
}

func TestWebWirelessUnsupported(t *testing.T) {
	a, _, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())
	wc.login("admin")

	code, m := wc.do("GET", "/api/wireless", nil, false)
	if code != http.StatusOK || m["supported"] != false {
		t.Fatalf("get wireless without radios: %d %v", code, m)
	}
	radios, _ := m["radios"].([]any)
	if len(radios) != 0 {
		t.Fatalf("expected empty radio list, got %v", m["radios"])
	}
	code, m = wc.do("POST", "/api/wireless", map[string]any{"radios": []any{
		map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678"},
	}}, true)
	if code != http.StatusBadRequest {
		t.Fatalf("save without wireless support: %d %v", code, m)
	}
}

func TestWebWirelessGetAndSave(t *testing.T) {
	a, fs, _ := newTestWebApp(t)
	for k, v := range map[string]string{
		"wireless.radio0.band":               "2g",
		"wireless.radio0.channel":            "auto",
		"wireless.radio0.htmode":             "HT20",
		"wireless.radio1.band":               "5g",
		"wireless.radio1.channel":            "36",
		"wireless.radio1.htmode":             "VHT80",
		"wireless.radio1.txpower":            "18",
		"wireless.default_radio0.device":     "radio0",
		"wireless.default_radio0.ssid":       "MTUN",
		"wireless.default_radio0.key":        "mtun8888",
		"wireless.default_radio0.encryption": "psk2+ccmp",
		"wireless.default_radio0.disabled":   "0",
		"wireless.default_radio1.device":     "radio1",
		"wireless.default_radio1.ssid":       "MTUN-5G",
		"wireless.default_radio1.key":        "mtun8888",
		"wireless.default_radio1.encryption": "psk2+ccmp",
		"wireless.default_radio1.disabled":   "0",
	} {
		fs.uci[k] = v
	}
	uciVal := func(k string) string {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		return fs.uci[k]
	}
	hasUCI := func(k string) bool {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		_, ok := fs.uci[k]
		return ok
	}
	countCalls := func(sub string) int {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		n := 0
		for _, c := range fs.calls {
			if strings.Contains(c, sub) {
				n++
			}
		}
		return n
	}

	wc := newWebClient(t, a.routes())
	wc.login("admin")

	code, m := wc.do("GET", "/api/wireless", nil, false)
	if code != http.StatusOK || m["supported"] != true {
		t.Fatalf("get wireless: %d %v", code, m)
	}
	radios, _ := m["radios"].([]any)
	if len(radios) != 2 {
		t.Fatalf("expected 2 radios, got %v", m["radios"])
	}
	r0 := radios[0].(map[string]any)
	r1 := radios[1].(map[string]any)
	if r0["device"] != "radio0" || r0["band"] != "2g" || r0["ssid"] != "MTUN" || r0["key"] != "mtun8888" || r0["enabled"] != true {
		t.Fatalf("radio0: %v", r0)
	}
	if r1["device"] != "radio1" || r1["band"] != "5g" || r1["ssid"] != "MTUN-5G" {
		t.Fatalf("radio1: %v", r1)
	}
	if r0["htmode"] != "HT20" || r0["txpower"] != "" || r0["channel"] != "auto" {
		t.Fatalf("radio0 radio options: %v", r0)
	}
	if r1["channel"] != "36" || r1["htmode"] != "VHT80" || r1["txpower"] != "18" {
		t.Fatalf("radio1 radio options: %v", r1)
	}

	bad := []map[string]any{
		{"radios": []any{map[string]any{"device": "radio9", "enabled": true, "ssid": "X", "key": "12345678"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "", "key": "12345678"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "short"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": strings.Repeat("a", 33), "key": "12345678"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "channel": "36"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "channel": "14"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "htmode": "VHT80"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "txpower": "0"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "txpower": "31"}}},
		{"radios": []any{map[string]any{"device": "radio0", "enabled": true, "ssid": "X", "key": "12345678", "txpower": "abc"}}},
		{"radios": []any{map[string]any{"device": "radio1", "enabled": true, "ssid": "X", "key": "12345678", "channel": "6"}}},
		{"radios": []any{map[string]any{"device": "radio1", "enabled": true, "ssid": "X", "key": "12345678", "channel": "165", "htmode": "VHT80"}}},
		{"radios": []any{map[string]any{"device": "radio1", "enabled": true, "ssid": "X", "key": "12345678", "htmode": "HE80"}}},
		{"radios": []any{}},
	}
	for i, b := range bad {
		code, _ := wc.do("POST", "/api/wireless", b, true)
		if code != http.StatusBadRequest {
			t.Fatalf("bad case %d: got status %d", i, code)
		}
	}
	if uciVal("wireless.default_radio0.ssid") != "MTUN" {
		t.Fatalf("bad input modified config: %v", uciVal("wireless.default_radio0.ssid"))
	}
	if uciVal("wireless.radio1.channel") != "36" || uciVal("wireless.radio1.htmode") != "VHT80" ||
		uciVal("wireless.radio1.txpower") != "18" || uciVal("wireless.radio0.htmode") != "HT20" {
		t.Fatalf("bad input modified radio options: %v", fs.uci)
	}

	// Rename 2.4G, change its key/channel/width/power; disable 5G while leaving its key
	// blank (keeps old key), move 5G to 149/HT40 and reset txpower to auto.
	body := map[string]any{"radios": []any{
		map[string]any{"device": "radio0", "enabled": true, "ssid": "Home", "key": "newpassword1", "channel": "6", "htmode": "HT40", "txpower": "20"},
		map[string]any{"device": "radio1", "enabled": false, "ssid": "MTUN-5G", "key": "", "channel": "149", "htmode": "HT40", "txpower": "auto"},
	}}
	code, m = wc.do("POST", "/api/wireless", body, true)
	if code != http.StatusOK || m["ok"] != true || m["reloaded"] != true {
		t.Fatalf("save wireless: %d %v", code, m)
	}
	if uciVal("wireless.default_radio0.ssid") != "Home" || uciVal("wireless.default_radio0.key") != "newpassword1" {
		t.Fatalf("radio0 not updated: %v", fs.uci)
	}
	if uciVal("wireless.default_radio1.disabled") != "1" || uciVal("wireless.default_radio1.key") != "mtun8888" {
		t.Fatalf("radio1 state wrong: disabled=%q key=%q", uciVal("wireless.default_radio1.disabled"), uciVal("wireless.default_radio1.key"))
	}
	if uciVal("wireless.radio0.channel") != "6" || uciVal("wireless.radio0.htmode") != "HT40" || uciVal("wireless.radio0.txpower") != "20" {
		t.Fatalf("radio0 options not updated: %v", fs.uci)
	}
	if uciVal("wireless.radio1.channel") != "149" || uciVal("wireless.radio1.htmode") != "HT40" {
		t.Fatalf("radio1 options not updated: %v", fs.uci)
	}
	if hasUCI("wireless.radio1.txpower") {
		t.Fatalf("radio1 txpower should be removed for auto, got %q", uciVal("wireless.radio1.txpower"))
	}
	if rs, _ := m["radios"].([]any); len(rs) != 2 || rs[1].(map[string]any)["txpower"] != "" {
		t.Fatalf("response radios: %v", m["radios"])
	}
	if !fs.hasCall("uci commit wireless") || !fs.hasCall("/sbin/wifi reload") {
		t.Fatalf("missing commit/reload calls: %v", fs.calls)
	}
	reloads := countCalls("/sbin/wifi reload")

	// Re-saving identical values must be a no-op (no extra Wi-Fi reload).
	code, m = wc.do("POST", "/api/wireless", body, true)
	if code != http.StatusOK || m["ok"] != true {
		t.Fatalf("resave wireless: %d %v", code, m)
	}
	if msg, _ := m["message"].(string); !strings.Contains(msg, "没有需要修改") {
		t.Fatalf("expected no-op message, got %q", msg)
	}
	if got := countCalls("/sbin/wifi reload"); got != reloads {
		t.Fatalf("no-op save reloaded wifi (%d -> %d)", reloads, got)
	}
}

func TestWebBrandTitle(t *testing.T) {
	a, fs, _ := newTestWebApp(t)
	wc := newWebClient(t, a.routes())

	// Public read before login: defaults to JI2.
	code, m := wc.do("GET", "/api/brand", nil, false)
	if code != http.StatusOK || m["title"] != "JI2" {
		t.Fatalf("default brand: %d %v", code, m)
	}

	// Saving requires an authenticated session with CSRF.
	if code, _ := wc.do("POST", "/api/system/brand", map[string]any{"title": "Home"}, false); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated brand save: %d", code)
	}
	wc.login("admin")
	if code, _ := wc.do("POST", "/api/system/brand", map[string]any{"title": "Home"}, false); code != http.StatusForbidden {
		t.Fatalf("missing csrf: %d", code)
	}
	long := strings.Repeat("名", maxBrandTitleRunes+1)
	if code, m := wc.do("POST", "/api/system/brand", map[string]any{"title": long}, true); code != http.StatusBadRequest {
		t.Fatalf("long title accepted: %d %v", code, m)
	}
	fs.mu.Lock()
	_, touched := fs.uci[brandTitleUCIKey]
	fs.mu.Unlock()
	if touched {
		t.Fatalf("invalid save modified uci: %v", fs.uci)
	}

	// Whitespace is collapsed and the value is persisted through UCI.
	code, m = wc.do("POST", "/api/system/brand", map[string]any{"title": "  Home   Gateway\n"}, true)
	if code != http.StatusOK || m["ok"] != true || m["title"] != "Home Gateway" {
		t.Fatalf("save brand: %d %v", code, m)
	}
	fs.mu.Lock()
	got := fs.uci[brandTitleUCIKey]
	fs.mu.Unlock()
	if got != "Home Gateway" || !fs.hasCall("uci commit system") {
		t.Fatalf("uci brand=%q calls=%v", got, fs.calls)
	}
	if code, m = wc.do("GET", "/api/brand", nil, false); code != http.StatusOK || m["title"] != "Home Gateway" {
		t.Fatalf("get brand after save: %d %v", code, m)
	}
	code, m = wc.do("GET", "/api/status", nil, false)
	sys, _ := m["system"].(map[string]any)
	if code != http.StatusOK || sys["title"] != "Home Gateway" {
		t.Fatalf("status brand: %d %v", code, m)
	}

	// An empty value resets to the default brand.
	code, m = wc.do("POST", "/api/system/brand", map[string]any{"title": "   "}, true)
	if code != http.StatusOK || m["title"] != "JI2" {
		t.Fatalf("reset brand: %d %v", code, m)
	}
	fs.mu.Lock()
	_, still := fs.uci[brandTitleUCIKey]
	fs.mu.Unlock()
	if still {
		t.Fatalf("reset did not delete uci option")
	}
	if code, m = wc.do("GET", "/api/brand", nil, false); code != http.StatusOK || m["title"] != "JI2" {
		t.Fatalf("brand after reset: %d %v", code, m)
	}
}
