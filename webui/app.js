/* mtun web console frontend - no external dependencies */
(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const PAGES = { overview: '概览', tunnel: '隧道', network: '网络', clients: '客户端', logs: '日志', system: '系统' };
  const PAGES_SUB = {
    overview: '实时状态与网络概览',
    tunnel: '服务器地址、密钥与策略路由',
    network: 'LAN、WAN、DNS 与无线网络',
    clients: '局域网在线设备与 DHCP 租约',
    logs: '路由器系统与隧道运行日志',
    system: '管理员密码与设备维护',
  };
  const SPARK_SAMPLES = 24;

  const state = {
    csrf: '',
    page: 'overview',
    status: null,
    clients: [],
    netData: null,
    wifi: null,
    rates: null,
    hist: [],
    rateRx: 0,
    rateTx: 0,
    pollTimer: 0,
    logTimer: 0,
    logDebounce: 0,
    logReqId: 0,
  };

  // ------------------------------------------------------------------ theme

  const THEME_KEY = 'mtun.theme';

  function savedTheme() {
    try {
      const v = localStorage.getItem(THEME_KEY);
      return v === 'light' || v === 'dark' ? v : '';
    } catch (e) {
      return '';
    }
  }

  function applyTheme(theme, persist) {
    const t = theme === 'light' ? 'light' : 'dark';
    document.documentElement.dataset.theme = t;
    if (persist) {
      try { localStorage.setItem(THEME_KEY, t); } catch (e) { /* ignore */ }
    }
    const label = t === 'light' ? '切换到深色主题' : '切换到浅色主题';
    document.querySelectorAll('[data-theme-toggle]').forEach((b) => {
      b.setAttribute('aria-label', label);
      b.setAttribute('title', label);
    });
  }

  function initTheme() {
    const cur = document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
    applyTheme(savedTheme() || cur, false);
    document.querySelectorAll('[data-theme-toggle]').forEach((b) => {
      b.addEventListener('click', () => {
        applyTheme(document.documentElement.dataset.theme === 'light' ? 'dark' : 'light', true);
      });
    });
    if (window.matchMedia) {
      const mq = window.matchMedia('(prefers-color-scheme: light)');
      const follow = (e) => { if (!savedTheme()) applyTheme(e.matches ? 'light' : 'dark', false); };
      if (mq.addEventListener) mq.addEventListener('change', follow);
      else if (mq.addListener) mq.addListener(follow);
    }
  }

  // ------------------------------------------------------------------ dom

  function h(tag, props, ...children) {
    const el = document.createElement(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v === null || v === undefined || v === false) continue;
        if (k === 'class') el.className = v;
        else if (k === 'text') el.textContent = v;
        else if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
        else el.setAttribute(k, v === true ? '' : String(v));
      }
    }
    for (const c of children.flat()) {
      if (c === null || c === undefined || c === false) continue;
      el.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
    return el;
  }

  function mono(text) {
    return h('span', { class: 'mono', text: text === null || text === undefined || text === '' ? '—' : String(text) });
  }

  function chips(list, emptyText) {
    if (!Array.isArray(list) || list.length === 0) {
      return h('span', { class: 'dim', text: emptyText || '—' });
    }
    const wrap = h('span');
    for (const item of list) wrap.append(h('span', { class: 'chip', text: item }));
    return wrap;
  }

  function okTag(text) {
    return h('span', { class: 'pill ok' }, h('i', { class: 'dot' }), text);
  }

  function warnTag(text) {
    return h('span', { class: 'pill warn' }, h('i', { class: 'dot' }), text);
  }

  function fillKV(dl, rows) {
    dl.textContent = '';
    for (const [label, val] of rows) {
      const dd = h('dd');
      if (val instanceof Node) dd.append(val);
      else dd.textContent = val === null || val === undefined || val === '' ? '—' : String(val);
      dl.append(h('dt', { text: label }), dd);
    }
  }

  // ------------------------------------------------------------------ format

  function fmtBytes(n) {
    n = Number(n) || 0;
    if (n < 0) n = 0;
    if (n < 1024) return Math.round(n) + ' B';
    if (n < 1048576) return (n / 1024).toFixed(n < 10240 ? 1 : 0) + ' KB';
    if (n < 1073741824) return (n / 1048576).toFixed(n < 104857600 ? 2 : 1) + ' MB';
    return (n / 1073741824).toFixed(2) + ' GB';
  }

  function fmtKB(kb) {
    return fmtBytes((Number(kb) || 0) * 1024);
  }

  function fmtNum(n) {
    return (Number(n) || 0).toLocaleString('en-US');
  }

  function fmtRate(bps) {
    if (!bps || bps <= 0) return '0 B/s';
    return fmtBytes(bps) + '/s';
  }

  function fmtUptime(sec) {
    sec = Math.floor(Number(sec) || 0);
    const d = Math.floor(sec / 86400);
    const hh = Math.floor((sec % 86400) / 3600);
    const mm = Math.floor((sec % 3600) / 60);
    if (d > 0) return d + ' 天 ' + hh + ' 小时';
    if (hh > 0) return hh + ' 小时 ' + mm + ' 分';
    if (mm > 0) return mm + ' 分 ' + (sec % 60) + ' 秒';
    return sec + ' 秒';
  }

  function fmtLease(ts) {
    if (!ts) return '—';
    const d = new Date(Number(ts) * 1000);
    if (Number.isNaN(d.getTime())) return '—';
    const p = (n) => String(n).padStart(2, '0');
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes());
  }

  function pct(used, total) {
    used = Number(used) || 0;
    total = Number(total) || 0;
    if (total <= 0) return 0;
    return Math.max(0, Math.min(100, (used / total) * 100));
  }

  const DOT_COUNT = 16;
  const DOT_IDS = ['ovCpuBar', 'ovMemBar', 'ovFlashBar'];

  function initDots() {
    for (const id of DOT_IDS) {
      const el = $(id);
      if (!el) continue;
      for (let i = 0; i < DOT_COUNT; i++) el.append(document.createElement('i'));
    }
  }

  function setDots(el, p) {
    p = Math.max(0, Math.min(100, Number(p) || 0));
    const on = p <= 0 ? 0 : Math.max(1, Math.round((p / 100) * DOT_COUNT));
    Array.from(el.children).forEach((d, i) => d.classList.toggle('on', i < on));
    el.classList.remove('warn', 'danger');
    if (p >= 90) el.classList.add('danger');
    else if (p >= 75) el.classList.add('warn');
    el.title = p.toFixed(1) + '%';
  }

  // ------------------------------------------------------------------ api / ui bits

  async function api(path, opts = {}) {
    const init = {
      method: opts.method || 'GET',
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    };
    if (opts.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    if (init.method !== 'GET' && init.method !== 'HEAD') {
      init.headers['X-CSRF-Token'] = state.csrf;
    }
    let res;
    try {
      res = await fetch(path, init);
    } catch (e) {
      throw new Error('无法连接路由器，请检查网络连接');
    }
    let data = null;
    const ct = res.headers.get('content-type') || '';
    if (ct.includes('application/json')) {
      try { data = await res.json(); } catch (e) { data = null; }
    }
    if (res.status === 401 && path !== '/api/login' && path !== '/api/auth') {
      showLogin();
      throw new Error('登录已过期，请重新登录');
    }
    if (!res.ok) {
      throw new Error((data && data.error) || ('请求失败（HTTP ' + res.status + '）'));
    }
    return data || {};
  }

  function toast(msg, kind, ms) {
    const el = h('div', { class: 'toast ' + (kind || 'info'), text: msg });
    $('toasts').append(el);
    const ttl = typeof ms === 'number' ? ms : 3600;
    setTimeout(() => {
      el.classList.add('out');
      setTimeout(() => el.remove(), 280);
    }, ttl);
  }

  function confirmDialog(opts) {
    return new Promise((resolve) => {
      const modal = $('modal');
      const ok = $('modalOk');
      const cancel = $('modalCancel');
      $('modalTitle').textContent = opts.title || '请确认';
      $('modalMsg').textContent = opts.message || '';
      ok.textContent = opts.okLabel || '确定';
      ok.className = 'btn ' + (opts.danger ? 'danger' : 'primary');
      modal.hidden = false;
      const onKey = (e) => { if (e.key === 'Escape') done(false); };
      function done(val) {
        modal.hidden = true;
        ok.onclick = null;
        cancel.onclick = null;
        document.removeEventListener('keydown', onKey);
        resolve(val);
      }
      ok.onclick = () => done(true);
      cancel.onclick = () => done(false);
      document.addEventListener('keydown', onKey);
      ok.focus();
    });
  }

  // ------------------------------------------------------------------ auth / navigation

  function fail2(err) {
    toast((err && err.message) || '操作失败', 'err', 5000);
  }

  function showLogin() {
    haltTimers();
    document.title = 'mtun 控制台';
    $('boot').hidden = true;
    $('appView').hidden = true;
    $('loginView').hidden = false;
    $('modal').hidden = true;
    document.body.classList.remove('nav-open');
    setTimeout(() => { try { $('loginPw').focus(); } catch (e) { /* ignore */ } }, 30);
  }

  function showApp() {
    $('boot').hidden = true;
    $('loginView').hidden = true;
    $('appView').hidden = false;
    const hash = (location.hash || '').replace(/^#\/?/, '');
    navigate(PAGES[hash] ? hash : 'overview', true);
    startPolling();
  }

  function haltTimers() {
    if (state.pollTimer) { clearInterval(state.pollTimer); state.pollTimer = 0; }
    stopLogTimer();
  }

  function startPolling() {
    if (state.pollTimer) clearInterval(state.pollTimer);
    state.pollTimer = setInterval(() => {
      if (document.hidden) return;
      if (state.page === 'overview') loadOverview(true);
      else if (state.page === 'tunnel') refreshTunnelStatusLine();
    }, 5000);
  }

  function navigate(page, replaceHash) {
    if (!PAGES[page]) page = 'overview';
    state.page = page;
    document.title = PAGES[page] + ' · mtun 控制台';
    document.querySelectorAll('.nav-item').forEach((b) => {
      const on = b.dataset.page === page;
      b.classList.toggle('active', on);
      if (on) b.setAttribute('aria-current', 'page'); else b.removeAttribute('aria-current');
    });
    document.querySelectorAll('.page').forEach((sec) => { sec.hidden = sec.id !== 'page-' + page; });
    $('pageTitle').textContent = PAGES[page];
    $('pageSub').textContent = PAGES_SUB[page] || '';
    document.body.classList.remove('nav-open');
    if (!replaceHash) history.replaceState(null, '', '#/' + page);
    stopLogTimer();
    if (page === 'overview') loadOverview(false);
    else if (page === 'tunnel') loadTunnel();
    else if (page === 'network') loadNetwork();
    else if (page === 'clients') loadClients();
    else if (page === 'logs') { loadLogs(); startLogTimer(); }
    else if (page === 'system') loadSystem();
  }

  // ------------------------------------------------------------------ overview

  function renderTunnelPill(t) {
    const el = $('tunnelPill');
    const span = el.querySelector('span');
    el.classList.remove('ok', 'warn', 'err', 'muted');
    if (!t || !t.configured) {
      el.classList.add('warn');
      span.textContent = '隧道 未配置';
    } else if (t.running) {
      el.classList.add('ok');
      span.textContent = '隧道 运行中';
    } else {
      el.classList.add('err');
      span.textContent = '隧道 已停止';
    }
  }

  async function loadOverview(silent) {
    try {
      const [st, cl] = await Promise.all([api('/api/status'), api('/api/clients')]);
      state.status = st;
      state.clients = (cl && cl.clients) || [];
      renderOverview();
    } catch (e) {
      if (!silent) fail2(e);
    }
  }

  function updateSpark() {
    const hist = state.hist;
    if (!hist.length) return;
    const W = 260;
    const H = 62;
    const padTop = 5;
    const slotW = W / (SPARK_SAMPLES - 1);
    let max = 1024;
    for (const p of hist) max = Math.max(max, p.rx || 0, p.tx || 0);
    const pow = Math.pow(10, Math.floor(Math.log10(max)));
    const ratio = max / pow;
    max = (ratio <= 2 ? 2 : ratio <= 5 ? 5 : 10) * pow;
    const offset = SPARK_SAMPLES - hist.length;
    const pts = (key) => hist.map((p, i) => {
      const x = (offset + i) * slotW;
      const v = Math.min(Math.max(p[key] || 0, 0), max);
      const y = H - (v / max) * (H - padTop);
      return x.toFixed(1) + ',' + y.toFixed(1);
    }).join(' ');
    $('ovSparkRx').setAttribute('points', pts('rx'));
    $('ovSparkTx').setAttribute('points', pts('tx'));
  }

  function renderOverview() {
    const s = state.status;
    if (!s) return;
    const sys = s.system || {};
    const net = s.network || {};
    const tun = s.tunnel || {};

    renderTunnelPill(tun);
    $('sideModel').textContent = sys.model || '未知设备';
    const rel = sys.release || '固件版本未知';
    $('sideRelease').textContent = rel;
    $('sideRelease').title = rel;

    // CPU + resource cards
    const cpu = Math.max(0, Math.min(100, Number(sys.cpu_pct) || 0));
    $('ovCpu').textContent = cpu.toFixed(1) + '%';
    setDots($('ovCpuBar'), cpu);
    $('ovCpuSub').textContent = '用户 ' + (Number(sys.cpu_user_pct) || 0).toFixed(1) + '%' +
      ' · 系统 ' + (Number(sys.cpu_sys_pct) || 0).toFixed(1) + '%' +
      ' · 软中断 ' + (Number(sys.cpu_softirq_pct) || 0).toFixed(1) + '%' +
      ' · 负载 ' + Number(sys.load1 || 0).toFixed(2);

    $('ovUptime').textContent = fmtUptime(sys.uptime_sec);
    const tm = String(sys.time || '');
    $('ovTime').textContent = '设备时间 ' + (tm.length >= 16 ? tm.slice(5, 16) : (tm || '—'));

    const memPct = pct(sys.mem_used_kb, sys.mem_total_kb);
    $('ovMem').textContent = memPct.toFixed(1) + '%';
    $('ovMemSub').textContent = '已用 ' + fmtKB(sys.mem_used_kb) + ' / ' + fmtKB(sys.mem_total_kb);
    setDots($('ovMemBar'), memPct);

    const flPct = pct(sys.flash_used_kb, sys.flash_total_kb);
    $('ovFlash').textContent = flPct.toFixed(1) + '%';
    $('ovFlashSub').textContent = '已用 ' + fmtKB(sys.flash_used_kb) + ' · 余 ' + fmtKB(sys.flash_avail_kb);
    setDots($('ovFlashBar'), flPct);

    const online = state.clients.filter((c) => c.online).length;
    $('ovClients').textContent = online + ' 在线';
    $('ovClientsSub').textContent = '租约 / ARP 记录 ' + state.clients.length + ' 条';

    // hero status
    const orb = $('ovOrb');
    orb.classList.remove('ok', 'warn', 'err');
    const title = $('ovTunTitle');
    const sub = $('ovTunSub');
    const tunState = $('ovTunState');
    tunState.textContent = '';
    if (!tun.configured) {
      orb.classList.add('warn');
      title.textContent = '未配置隧道';
      sub.textContent = '请到「隧道」页填写服务器地址与预共享密钥';
      tunState.append(warnTag('未配置'));
      tunState.append(h('span', { class: 'pill' }, '出口未启用'));
    } else if (tun.running) {
      orb.classList.add('ok');
      title.textContent = '隧道运行中';
      sub.textContent = (tun.server || '—') + ' · ' + (tun.tun || 'mtun0') + (tun.iface_up ? ' 已启用' : '');
      tunState.append(okTag('运行中'));
      if (tun.pid) tunState.append(h('span', { class: 'pill' }, 'PID ' + tun.pid + ' · ' + fmtKB(tun.rss_kb)));
      if (tun.iface_up) tunState.append(h('span', { class: 'pill' }, tun.tun + ' 已启用'));
      if (tun.policy_ok) tunState.append(okTag('策略路由已生效'));
    } else {
      orb.classList.add('err');
      title.textContent = '隧道已停止';
      sub.textContent = '流量按 fail-closed 丢弃，请查看下方日志定位原因';
      tunState.append(h('span', { class: 'pill err' }, h('i', { class: 'dot' }), '已停止'));
      tunState.append(h('span', { class: 'pill' }, '查看日志定位原因'));
    }

    const wan = net.wan || {};
    const wan6 = net.wan6 || {};
    $('ovWanTag').textContent = 'WAN ' + (wan.up ? '已连接' : '未连接');

    fillKV($('ovNet'), [
      ['LAN 地址', mono((net.lan_ip || '—') + ' / ' + (net.lan_netmask || '—'))],
      ['LAN MAC', mono(net.lan_mac || '—')],
      ['WAN IPv4', chips(wan.ipv4, wan.up ? '未分配' : '未连接')],
      ['WAN IPv6', chips(wan6.ipv6, wan6.up ? '未分配' : '未连接')],
      ['WAN 网关', mono(wan.gateway || '—')],
      ['默认路由 v4', mono(net.default_v4 || '无')],
      ['默认路由 v6', mono(net.default_v6 || '无')],
    ]);

    // rate calculation between polls
    const now = Date.now();
    if (state.rates && now > state.rates.t) {
      const dt = (now - state.rates.t) / 1000;
      const rx = Number(tun.rx_bytes) || 0;
      const tx = Number(tun.tx_bytes) || 0;
      if (dt >= 0.8 && rx >= state.rates.rx && tx >= state.rates.tx) {
        state.rateRx = (rx - state.rates.rx) / dt;
        state.rateTx = (tx - state.rates.tx) / dt;
      } else {
        state.rateRx = 0;
        state.rateTx = 0;
      }
    }
    state.rates = { t: now, rx: Number(tun.rx_bytes) || 0, tx: Number(tun.tx_bytes) || 0 };

    if (!state.hist.length) {
      state.hist = Array.from({ length: SPARK_SAMPLES - 1 }, () => ({ rx: 0, tx: 0 }));
    }
    state.hist.push({ rx: state.rateRx, tx: state.rateTx });
    if (state.hist.length > SPARK_SAMPLES) state.hist.shift();
    updateSpark();

    $('ovRateRx').textContent = fmtRate(state.rateRx);
    $('ovRateTx').textContent = fmtRate(state.rateTx);
    $('ovRxTotal').textContent = '累计 ↓ ' + fmtBytes(tun.rx_bytes);
    $('ovTxTotal').textContent = '累计 ↑ ' + fmtBytes(tun.tx_bytes);

    const policyNode = tun.policy_ok
      ? okTag('已生效')
      : warnTag(tun.rule_ok ? '规则在、路由缺失' : '未生效');

    fillKV($('ovTun'), [
      ['服务器', mono(tun.server || '—')],
      ['隧道地址', mono((tun.addr || '—') + ' · MTU ' + (tun.mtu || '—'))],
      ['策略路由', policyNode],
      ['路由表 200', mono(tun.policy_ok ? 'default dev ' + tun.tun : '无隧道默认路由')],
      ['流量累计', mono('↓ ' + fmtBytes(tun.rx_bytes) + ' · ↑ ' + fmtBytes(tun.tx_bytes))],
      ['实时速率', mono('↓ ' + fmtRate(state.rateRx) + ' · ↑ ' + fmtRate(state.rateTx))],
      ['进程 CPU', mono((Number(tun.proc_cpu_pct) || 0).toFixed(1) + '% 单核 · RSS ' + fmtKB(tun.rss_kb))],
    ]);
    $('ovTunLog').textContent = tun.last_log || '暂无 mtun 日志';
  }

  // ------------------------------------------------------------------ tunnel page

  function renderTunMetrics(t) {
    const proc = t.proc || {};
    const udp = t.udp || {};
    const age = $('tunProcAge');
    if (age) {
      if (proc.present) age.textContent = '运行 ' + fmtUptime(proc.uptime_sec) + ' · 5 秒刷新';
      else age.textContent = t.running ? '等待进程上报…' : '进程未运行';
    }
    fillKV($('tunProcStats'), [
      ['进程 CPU', mono((Number(t.proc_cpu_pct) || 0).toFixed(1) + '% 单核')],
      ['收发数据包', mono('收 ' + fmtNum(proc.rx_packets) + ' · 发 ' + fmtNum(proc.tx_packets))],
      ['发送失败', mono(fmtNum(proc.tx_errors) + ' 次 · 保活 ' + fmtNum(proc.keepalive_tx))],
      ['重放 / 过旧', mono(fmtNum(proc.rx_replay) + ' 包')],
      ['认证失败', mono(fmtNum(proc.rx_auth_fail) + ' 包')],
      ['无会话丢弃', mono(fmtNum(proc.rx_no_session) + ' 包')],
      ['TUN 写入失败', mono(fmtNum(proc.tun_write_err) + ' 包')],
      ['握手', mono('成功 ' + fmtNum(proc.handshake_ok) + ' · 超时 ' + fmtNum(proc.handshake_timeout))],
    ]);
    fillKV($('tunKernelStats'), [
      ['TUN 收 / 发', mono(fmtNum(t.rx_packets) + ' / ' + fmtNum(t.tx_packets) + ' 包')],
      ['TUN 丢 / 错', mono('丢 ↓' + fmtNum(t.rx_dropped) + ' ↑' + fmtNum(t.tx_dropped) +
        ' · 错 ↓' + fmtNum(t.rx_errors) + ' ↑' + fmtNum(t.tx_errors))],
      ['UDP 收发', mono('收 ' + fmtNum(udp.in_datagrams) + ' · 发 ' + fmtNum(udp.out_datagrams))],
      ['UDP 接收错误', mono('InErrors ' + fmtNum(udp.in_errors) + ' · Rcvbuf ' + fmtNum(udp.rcvbuf_errors))],
      ['UDP 发送错误', mono('Sndbuf ' + fmtNum(udp.sndbuf_errors) + ' · NoPorts ' + fmtNum(udp.no_ports))],
      ['软中断丢包', mono(fmtNum(udp.softnet_dropped) + '（softnet）')],
    ]);
  }

  function renderTunStatusLine(t) {
    if (!t) { $('tunStatusLine').textContent = '—'; return; }
    let s;
    if (!t.configured) s = '未配置（SERVER / KEY 仍为占位值）';
    else if (t.running) s = '运行中 · PID ' + t.pid + ' · ' + fmtKB(t.rss_kb) + (t.policy_ok ? ' · 策略路由已生效' : ' · 策略路由未生效');
    else s = '已停止';
    $('tunStatusLine').textContent = s;
    renderTunMetrics(t);
  }

  async function loadTunnel() {
    try {
      const d = await api('/api/tunnel');
      $('tunServer').value = d.server || '';
      $('tunKey').value = d.key || '';
      $('tunName').value = d.tun || '';
      $('tunAddr').value = d.addr || '';
      $('tunMtu').value = d.mtu || 1360;
      $('tunMark').value = d.mark || '';
      $('tunLan').value = d.lan || '';
      renderTunStatusLine(d.status);
      $('tunProbe').hidden = true;
    } catch (e) { fail2(e); }
  }

  async function refreshTunnelStatusLine() {
    try {
      const d = await api('/api/tunnel');
      renderTunStatusLine(d.status);
    } catch (e) { /* ignore */ }
  }

  function renderProbe(r) {
    const box = $('tunProbe');
    box.textContent = '';
    box.hidden = false;
    const row = (label, val, cls) => h('div', { class: 'probe-row' },
      h('span', { class: 'probe-label', text: label }),
      h('span', { class: 'probe-val ' + (cls || ''), text: val === null || val === undefined || val === '' ? '—' : String(val) }));
    if (r.server_ip) box.append(row('服务器地址', r.server_ip, 'ok'));
    if (r.route) box.append(row('路由查找 (ip route get)', r.route, r.route.indexOf('查询失败') === 0 ? 'err' : ''));
    if (r.policy_ok !== undefined) {
      box.append(row('策略路由', r.policy_ok ? '已生效 —— 路由器自身流量也会走隧道' : '未生效 —— 路由器自身流量不走隧道', r.policy_ok ? 'ok' : 'warn'));
    }
    if (r.egress_ip) {
      let note = r.egress_ip;
      if (r.egress_direct) note += '  （警告：策略路由未生效，这不是经隧道的出口）';
      box.append(row('出口 IP', note, r.egress_direct ? 'warn' : 'ok'));
    }
    if (r.error) box.append(row('错误', r.error, 'err'));
  }

  async function tunnelAction(action, okMsg) {
    try {
      const r = await api('/api/tunnel/action', { method: 'POST', body: { action } });
      toast(r.message || okMsg || '已执行', 'ok', 3800);
      setTimeout(refreshTunnelStatusLine, 1200);
      return r;
    } catch (e) { fail2(e); return null; }
  }

  // ------------------------------------------------------------------ network page

  function renderWanInfo(d) {
    const w = d.wan || {};
    const w6 = d.wan6 || {};
    fillKV($('netWan'), [
      ['WAN 协议', (w.proto || 'dhcp') + (w.device ? ' · ' + w.device : '')],
      ['WAN 状态', w.up ? okTag('已连接') : warnTag('未连接')],
      ['IPv4 地址', chips(w.ipv4, '未获取')],
      ['IPv4 网关', mono(w.gateway || '—')],
      ['IPv4 DNS', chips(w.dns, '未获取')],
      ['默认路由', mono(d.default_v4 || '无')],
      ['IPv6 Underlay', w6.up ? okTag('已连接') : warnTag('未连接')],
      ['IPv6 地址', chips(w6.ipv6, '未获取')],
      ['IPv6 网关', mono(w6.gateway6 || '—')],
      ['IPv6 路由', mono(d.default_v6 || '无')],
    ]);
  }

  async function loadNetwork() {
    loadWifi();
    try {
      const d = await api('/api/network');
      state.netData = d;
      $('netHostname').value = d.hostname || '';
      $('netLanIp').value = d.lan_ip || '';
      $('netLanMask').value = d.lan_netmask || '';
      $('netDhcpStart').value = d.dhcp_start;
      $('netDhcpLimit').value = d.dhcp_limit;
      $('netDns').value = (d.dns_servers || []).join(', ');
      $('netLanMac').textContent = d.lan_mac ? 'MAC ' + d.lan_mac : '';
      renderWanInfo(d);
    } catch (e) { fail2(e); }
  }

  // ------------------------------------------------------------------ wifi card

  function bandLabel(band) {
    if (band === '2g') return '2.4 GHz';
    if (band === '5g') return '5 GHz';
    if (band === '6g') return '6 GHz';
    return band || '无线';
  }

  const WIFI_CHANNELS = {
    '2g': ['auto', '1', '2', '3', '4', '5', '6', '7', '8', '9', '10', '11', '12', '13'],
    '5g': ['auto', '36', '40', '44', '48', '52', '56', '60', '64', '149', '153', '157', '161', '165'],
  };
  const WIFI_HTMODES = {
    '2g': [['HT20', '20 MHz'], ['HT40', '40 MHz']],
    '5g': [['HT20', '20 MHz'], ['HT40', '40 MHz'], ['VHT80', '80 MHz']],
  };
  const DFS_5G = new Set(['52', '56', '60', '64']);

  function channelOptions(band, current) {
    let list = WIFI_CHANNELS[band] || ['auto'];
    if (current && !list.includes(current)) list = [current].concat(list);
    return list.map((v) => {
      if (v === 'auto') return [v, '自动'];
      return [v, v + (DFS_5G.has(v) ? ' (DFS)' : '')];
    });
  }

  function htmodeOptions(band, current) {
    const list = (WIFI_HTMODES[band] || [['HT20', '20 MHz']]).slice();
    if (current && !list.some(([v]) => v === current)) list.unshift([current, current]);
    return list;
  }

  function selectField(options, value) {
    const sel = h('select', { class: 'select' });
    for (const [v, label] of options) {
      const opt = h('option', { value: v, text: label });
      if (v === value) opt.selected = true;
      sel.append(opt);
    }
    if (!value) sel.value = options[0][0];
    return sel;
  }

  const POWER_DEFAULT = 17;
  const POWER_MIN = 1;
  const POWER_MAX = 20;

  // 发射功率：滑块 1–20 dBm + “自动”（不写 txpower，交给驱动默认）。
  // 若 UCI 里已有更大的历史值（后端允许到 30），滑块上限随之放大以原样保留。
  function powerField(r) {
    const cur = Number(r.txpower);
    const autoOn = !(Number.isInteger(cur) && cur >= 1 && cur <= 30);
    let val = autoOn ? POWER_DEFAULT : cur;
    const max = Math.max(POWER_MAX, val);
    const range = h('input', { type: 'range', class: 'range', min: String(POWER_MIN), max: String(max), step: '1', 'aria-label': bandLabel(r.band) + ' 发射功率（dBm）' });
    range.value = String(val);
    const auto = h('input', { type: 'checkbox' });
    auto.checked = autoOn;
    const out = h('output', { class: 'power-val' });
    const sync = () => {
      range.disabled = auto.checked;
      out.textContent = auto.checked ? '自动' : range.value + ' dBm';
      out.classList.toggle('is-auto', auto.checked);
    };
    range.addEventListener('input', sync);
    auto.addEventListener('change', sync);
    sync();
    const el = h('div', { class: 'field power-field' },
      h('span', { class: 'power-head' }, '发射功率', out),
      h('div', { class: 'power-ctl' },
        range,
        h('label', { class: 'check power-auto' }, auto, '自动')),
      h('small', { text: POWER_MIN + '–' + POWER_MAX + ' dBm，越大越强（' + POWER_MAX + ' dBm = 100 mW）' }));
    return { el, range, auto };
  }

  function renderWifi(data) {
    const list = $('wifiList');
    list.textContent = '';
    const radios = (data && data.radios) || [];
    const supported = !!(data && data.supported) && radios.length > 0;
    $('wifiEmpty').hidden = supported;
    $('wifiActions').hidden = !supported;
    $('wifiHint').textContent = supported ? radios.length + ' 个频段' : '';
    for (const r of radios) {
      const en = h('input', { type: 'checkbox', class: 'switch', 'aria-label': bandLabel(r.band) + ' 启用' });
      en.checked = !!r.enabled;
      const ssid = h('input', { type: 'text', maxlength: '32', spellcheck: 'false', autocomplete: 'off' });
      ssid.value = r.ssid || '';
      const key = h('input', { type: 'text', maxlength: '63', spellcheck: 'false', autocomplete: 'off' });
      key.value = r.key || '';
      const channel = selectField(channelOptions(r.band, r.channel || 'auto'), r.channel || 'auto');
      const htmode = selectField(htmodeOptions(r.band, r.htmode || ''), r.htmode || '');
      const power = powerField(r);
      const item = h('div', { class: 'wifi-radio', 'data-device': r.device },
        h('div', { class: 'wifi-radio-head' },
          h('span', { class: 'band-chip', text: bandLabel(r.band) }),
          h('label', { class: 'check' }, en, ' 启用')),
        h('div', { class: 'form-grid' },
          h('label', { class: 'field' }, h('span', { text: '网络名称（SSID）' }), ssid),
          h('label', { class: 'field' }, h('span', { text: '密码' }), key)),
        h('div', { class: 'form-grid cols-3 wifi-radio-adv' },
          h('label', { class: 'field' }, h('span', { text: '信道' }), channel),
          h('label', { class: 'field' }, h('span', { text: '频宽' }), htmode),
          power.el));
      item._el = { en, ssid, key, channel, htmode, powerRange: power.range, powerAuto: power.auto };
      list.append(item);
    }
  }

  async function loadWifi() {
    try {
      const d = await api('/api/wireless');
      state.wifi = d;
      renderWifi(d);
    } catch (e) { fail2(e); }
  }

  // ------------------------------------------------------------------ clients page

  async function loadClients() {
    try {
      const r = await api('/api/clients');
      const rows = r.clients || [];
      state.clients = rows;
      const tb = $('clientsBody');
      tb.textContent = '';
      $('clientsEmpty').hidden = rows.length > 0;
      for (const c of rows) {
        const tr = h('tr');
        tr.append(h('td', { class: 'cell-strong', text: c.hostname || '未命名设备' }));
        tr.append(h('td', { class: 'col-mono', text: c.ip || '—' }));
        tr.append(h('td', { class: 'col-mono', text: c.mac || '—' }));
        const st = h('td', { class: 'col-status' });
        if (c.online) st.append(okTag('在线'));
        else st.append(h('span', { class: 'pill muted' }, h('i', { class: 'dot' }), '离线'));
        tr.append(st);
        const dt = h('td', { class: 'col-date', text: fmtLease(c.expires) });
        if (c.expires) dt.title = new Date(c.expires * 1000).toLocaleString('zh-CN', { hour12: false });
        tr.append(dt);
        tb.append(tr);
      }
    } catch (e) { fail2(e); }
  }

  // ------------------------------------------------------------------ logs page

  function renderLogs(lines, query) {
    const box = $('logBox');
    box.textContent = '';
    if (!lines.length) {
      box.append(h('div', { class: 'dim', text: query ? '没有匹配「' + query + '」的日志' : '当前没有日志输出' }));
      return;
    }
    const ql = (query || '').toLowerCase();
    for (const line of lines) {
      let cls = 'log-line-item';
      const low = line.toLowerCase();
      if (low.includes('daemon.err') || low.includes('error') || low.includes('fail') || low.includes('denied') || low.includes('reject')) cls += ' err';
      else if (low.includes('warn')) cls += ' warn';
      if (ql && low.includes(ql)) cls += ' hit';
      box.append(h('div', { class: cls, text: line }));
    }
    box.scrollTop = box.scrollHeight;
  }

  async function loadLogs() {
    const reqId = ++state.logReqId;
    const lines = $('logLines').value;
    const q = $('logFilter').value.trim();
    let url = '/api/logs?lines=' + encodeURIComponent(lines);
    if (q) url += '&q=' + encodeURIComponent(q);
    try {
      const r = await api(url);
      if (reqId !== state.logReqId) return;
      renderLogs(r.lines || [], q);
    } catch (e) {
      if (reqId === state.logReqId) fail2(e);
    }
  }

  function stopLogTimer() {
    if (state.logTimer) { clearInterval(state.logTimer); state.logTimer = 0; }
  }

  function startLogTimer() {
    stopLogTimer();
    if (!$('logAuto').checked) return;
    state.logTimer = setInterval(() => {
      if (!document.hidden && state.page === 'logs') loadLogs();
    }, 4000);
  }

  // ------------------------------------------------------------------ system page

  function renderAbout(st) {
    const s = st.system || {};
    fillKV($('sysAbout'), [
      ['型号', s.model || '—'],
      ['固件', s.release || '—'],
      ['内核', mono(s.kernel || '—')],
      ['架构', mono(s.arch || '—')],
      ['主机名', mono(s.hostname || '—')],
      ['CPU', (Number(s.cpu_pct) || 0).toFixed(1) + '% · ' + (Number(s.cpu_cores) || 1) + ' 核'],
      ['负载', Number(s.load1 || 0).toFixed(2) + ' / ' + Number(s.load5 || 0).toFixed(2) + ' / ' + Number(s.load15 || 0).toFixed(2)],
      ['内存', fmtKB(s.mem_used_kb) + ' / ' + fmtKB(s.mem_total_kb)],
      ['存储', fmtKB(s.flash_used_kb) + ' / ' + fmtKB(s.flash_total_kb)],
    ]);
  }

  async function loadSystem() {
    try {
      const st = await api('/api/status');
      state.status = st;
      renderTunnelPill(st.tunnel);
      $('sideModel').textContent = (st.system && st.system.model) || '未知设备';
      $('sideRelease').textContent = (st.system && st.system.release) || '固件版本未知';
      renderAbout(st);
    } catch (e) { fail2(e); }
  }

  async function runSystemAction(action, btn) {
    if (action === 'reboot') {
      const ok = await confirmDialog({
        title: '重启路由器',
        message: '重启期间有线与隧道网络会中断约 30 秒，确认现在重启？',
        okLabel: '确认重启',
        danger: true,
      });
      if (!ok) return;
    }
    if (action === 'reload_network' || action === 'restart_wan') {
      const ok = await confirmDialog({
        title: action === 'restart_wan' ? '重连 WAN' : '重载网络配置',
        message: '网络会短暂中断几秒钟，确认继续？',
        okLabel: '确认执行',
      });
      if (!ok) return;
    }
    const old = btn ? btn.textContent : '';
    if (btn) { btn.disabled = true; btn.textContent = '执行中…'; }
    try {
      const r = await api('/api/system/action', { method: 'POST', body: { action } });
      toast(r.message || '已执行', 'ok', 4200);
      if (action === 'reboot') {
        setTimeout(() => { toast('设备重启中，约 30 秒后可重新连接', 'warn', 6000); }, 1500);
      }
      setTimeout(() => {
        if (state.page === 'overview') loadOverview(true);
        else if (state.page === 'network') loadNetwork();
        else if (state.page === 'system') loadSystem();
        refreshTunnelStatusLine();
      }, 2500);
    } catch (e) { fail2(e); }
    finally { if (btn) { btn.disabled = false; btn.textContent = old; } }
  }

  // ------------------------------------------------------------------ event bindings

  function bind() {
    $('loginForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const pw = $('loginPw').value;
      if (!pw) { $('loginErr').textContent = '请输入密码'; return; }
      const btn = $('loginBtn');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '登录中…';
      $('loginErr').textContent = '';
      try {
        const r = await api('/api/login', { method: 'POST', body: { password: pw } });
        state.csrf = r.csrf || '';
        $('loginPw').value = '';
        showApp();
      } catch (err) {
        $('loginErr').textContent = (err && err.message) || '登录失败';
        $('loginPw').select();
      } finally {
        btn.disabled = false;
        btn.textContent = old;
      }
    });

    $('logoutBtn').addEventListener('click', async () => {
      try { await api('/api/logout', { method: 'POST', body: {} }); } catch (e) { /* ignore */ }
      state.csrf = '';
      state.rates = null;
      state.hist = [];
      showLogin();
    });

    document.querySelectorAll('.nav-item').forEach((b) => {
      b.addEventListener('click', () => navigate(b.dataset.page));
    });

    $('navToggle').addEventListener('click', () => document.body.classList.toggle('nav-open'));
    $('navScrim').addEventListener('click', () => document.body.classList.remove('nav-open'));

    window.addEventListener('hashchange', () => {
      const p = (location.hash || '').replace(/^#\/?/, '');
      if (PAGES[p] && p !== state.page) navigate(p, true);
    });

    $('refreshBtn').addEventListener('click', () => {
      if (state.page === 'overview') loadOverview(false);
      else if (state.page === 'tunnel') loadTunnel();
      else if (state.page === 'network') loadNetwork();
      else if (state.page === 'clients') loadClients();
      else if (state.page === 'logs') loadLogs();
      else if (state.page === 'system') loadSystem();
    });

    // ---- tunnel form
    $('tunKeyToggle').addEventListener('click', () => {
      const inp = $('tunKey');
      const show = inp.type === 'password';
      inp.type = show ? 'text' : 'password';
      $('tunKeyToggle').textContent = show ? '隐藏' : '显示';
    });

    $('tunKeyGen').addEventListener('click', async () => {
      try {
        const r = await api('/api/tunnel/action', { method: 'POST', body: { action: 'genkey' } });
        $('tunKey').value = r.key || '';
        $('tunKey').type = 'text';
        $('tunKeyToggle').textContent = '隐藏';
        toast('已生成新密钥，点击「保存并重启隧道」后生效；请同步更新 VPS 端', 'warn', 5200);
      } catch (e) { fail2(e); }
    });

    $('tunForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const body = {
        server: $('tunServer').value.trim(),
        key: $('tunKey').value.trim(),
        tun: $('tunName').value.trim(),
        addr: $('tunAddr').value.trim(),
        mtu: parseInt($('tunMtu').value, 10) || 0,
        mark: $('tunMark').value.trim(),
        lan: $('tunLan').value.trim(),
      };
      const btn = $('tunSave');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '保存中…';
      try {
        const r = await api('/api/tunnel', { method: 'POST', body });
        toast(r.message || '已保存', r.restarted ? 'ok' : 'warn', 4800);
        setTimeout(refreshTunnelStatusLine, 1500);
      } catch (err) { fail2(err); }
      finally { btn.disabled = false; btn.textContent = old; }
    });

    $('tunNetup').addEventListener('click', () => tunnelAction('netup', '策略路由已重新应用'));
    $('tunStop').addEventListener('click', async () => {
      const ok = await confirmDialog({
        title: '停止隧道',
        message: '停止后所有走隧道的流量会被丢弃（fail-closed），不会回落到直连。确认停止？',
        okLabel: '停止隧道',
        danger: true,
      });
      if (!ok) return;
      await tunnelAction('stop', '隧道已停止');
    });

    $('tunProbeBtn').addEventListener('click', async () => {
      const btn = $('tunProbeBtn');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '诊断中…';
      const box = $('tunProbe');
      box.hidden = false;
      box.textContent = '';
      box.append(h('div', { class: 'probe-row' },
        h('span', { class: 'probe-label', text: '状态' }),
        h('span', { class: 'probe-val', text: '正在解析地址并探测出口，最多约 20 秒…' })));
      try {
        const r = await api('/api/tunnel/action', { method: 'POST', body: { action: 'test' } });
        renderProbe(r);
      } catch (e) {
        renderProbe({ error: (e && e.message) || '诊断失败' });
      } finally {
        btn.disabled = false;
        btn.textContent = old;
      }
    });

    // ---- network form
    $('netForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const body = {
        hostname: $('netHostname').value.trim(),
        lan_ip: $('netLanIp').value.trim(),
        lan_netmask: $('netLanMask').value.trim(),
        dhcp_start: parseInt($('netDhcpStart').value, 10) || 0,
        dhcp_limit: parseInt($('netDhcpLimit').value, 10) || 0,
        dns_servers: $('netDns').value.split(/[\s,，;；]+/).map((s) => s.trim()).filter(Boolean),
      };
      const cur = state.netData || {};
      const lanChanged = body.lan_ip !== cur.lan_ip || body.lan_netmask !== cur.lan_netmask;
      if (lanChanged) {
        const ok = await confirmDialog({
          title: '修改 LAN 地址',
          message: '保存后本页面连接会立即断开。你的电脑需要重新获取新网段的 IP（重新插拔网线或手动更新 IP）后才能访问 http://' + body.lan_ip + '/。确认继续？',
          okLabel: '保存并应用',
          danger: true,
        });
        if (!ok) return;
      }
      const btn = $('netSave');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '保存中…';
      try {
        const r = await api('/api/network', { method: 'POST', body });
        toast(r.message || '已保存', lanChanged ? 'warn' : 'ok', lanChanged ? 9000 : 4200);
        if (lanChanged) {
          $('netSave').disabled = true;
        } else {
          const d = await api('/api/network');
          state.netData = d;
          $('netLanMac').textContent = d.lan_mac ? 'MAC ' + d.lan_mac : '';
          renderWanInfo(d);
        }
      } catch (err) { fail2(err); }
      finally { btn.disabled = false; btn.textContent = old; }
    });

    $('wanReconnect').addEventListener('click', () => runSystemAction('restart_wan', $('wanReconnect')));

    // ---- wifi form
    $('wifiForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const radios = [];
      for (const item of $('wifiList').children) {
        if (!item._el) continue;
        radios.push({
          device: item.dataset.device,
          enabled: item._el.en.checked,
          ssid: item._el.ssid.value.trim(),
          key: item._el.key.value,
          channel: item._el.channel.value,
          htmode: item._el.htmode.value,
          txpower: item._el.powerAuto.checked ? 'auto' : String(item._el.powerRange.value),
        });
      }
      if (!radios.length) { toast('当前固件不支持无线', 'warn'); return; }
      for (const r of radios) {
        if (!r.ssid) { toast('SSID 不能为空', 'warn'); return; }
        if (!r.key || r.key.length < 8 || r.key.length > 63) { toast('Wi-Fi 密码需为 8–63 位', 'warn'); return; }
        if (r.txpower !== 'auto' && !(/^\d+$/.test(r.txpower) && Number(r.txpower) >= 1 && Number(r.txpower) <= 30)) {
          toast('发射功率需在 1–30 dBm 范围内，或勾选“自动”', 'warn');
          return;
        }
      }
      const ok = await confirmDialog({
        title: '应用无线配置',
        message: 'Wi-Fi 会重启，所有无线设备将短暂断开并自动重连。若你正通过 Wi-Fi 访问本页面，连接会断开。确认继续？',
        okLabel: '保存并应用',
      });
      if (!ok) return;
      const btn = $('wifiSave');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '保存中…';
      try {
        const r = await api('/api/wireless', { method: 'POST', body: { radios } });
        toast(r.message || '已保存', r.reloaded === false ? 'warn' : 'ok', 4600);
        if (r.radios) {
          state.wifi = { supported: r.supported !== false, radios: r.radios };
          renderWifi(state.wifi);
        }
      } catch (err) { fail2(err); }
      finally { btn.disabled = false; btn.textContent = old; }
    });

    // ---- clients
    $('clientsRefresh').addEventListener('click', loadClients);

    // ---- logs
    $('logRefresh').addEventListener('click', loadLogs);
    $('logLines').addEventListener('change', loadLogs);
    $('logAuto').addEventListener('change', startLogTimer);
    $('logFilter').addEventListener('input', () => {
      if (state.logDebounce) clearTimeout(state.logDebounce);
      state.logDebounce = setTimeout(() => { loadLogs(); }, 350);
    });
    $('logBox').addEventListener('scroll', () => { /* reserved */ });

    // ---- system password
    $('pwdForm').addEventListener('submit', async (e) => {
      e.preventDefault();
      const oldPw = $('pwdOld').value;
      const newPw = $('pwdNew').value;
      const newPw2 = $('pwdNew2').value;
      if (!oldPw || !newPw) { toast('请填写当前密码与新密码', 'warn'); return; }
      if (newPw.length < 6) { toast('新密码至少 6 位', 'warn'); return; }
      if (newPw !== newPw2) { toast('两次输入的新密码不一致', 'err'); return; }
      const ok = await confirmDialog({
        title: '修改管理员密码',
        message: '修改后 SSH 与 Web 控制台都需使用新密码；其他已登录的会话会被注销。确认继续？',
        okLabel: '确认修改',
      });
      if (!ok) return;
      try {
        const r = await api('/api/system/password', { method: 'POST', body: { old: oldPw, new: newPw } });
        toast(r.message || '密码已修改', 'ok', 5000);
        $('pwdOld').value = '';
        $('pwdNew').value = '';
        $('pwdNew2').value = '';
      } catch (err) { fail2(err); }
    });

    // ---- global delegation for [data-goto] and [data-action]
    document.addEventListener('click', (e) => {
      const t = e.target instanceof Element ? e.target : null;
      if (!t) return;
      const gotoBtn = t.closest('[data-goto]');
      if (gotoBtn) { navigate(gotoBtn.dataset.goto); return; }
      const actBtn = t.closest('[data-action]');
      if (actBtn) { runSystemAction(actBtn.dataset.action, actBtn); }
    });

    // ---- overview quick restart tunnel
    $('ovRestartTun').addEventListener('click', async () => {
      const btn = $('ovRestartTun');
      const old = btn.textContent;
      btn.disabled = true;
      btn.textContent = '重启中…';
      try {
        const r = await api('/api/system/action', { method: 'POST', body: { action: 'restart_mtun' } });
        toast(r.message || '隧道服务已重启', 'ok');
        setTimeout(() => loadOverview(true), 1800);
      } catch (err) { fail2(err); }
      finally { btn.disabled = false; btn.textContent = old; }
    });
  }

  async function boot() {
    initTheme();
    initDots();
    bind();
    try {
      const r = await api('/api/auth');
      if (r.authed) {
        state.csrf = r.csrf || '';
        showApp();
      } else {
        showLogin();
      }
    } catch (e) {
      showLogin();
      toast((e && e.message) || '无法连接路由器', 'err', 5000);
    }
  }

  boot();
})();
