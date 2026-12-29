#!/bin/sh
# mtun VPS 一键安装 / 升级脚本（Debian/Ubuntu · systemd · root）
#
# 用法（在 VPS 上以 root 执行）：
#   curl -fsSL https://raw.githubusercontent.com/Antillea/JI2/main/deploy/vps/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/Antillea/JI2/main/deploy/vps/install.sh | KEY='<base64>' sh
#
# 可选环境变量（写在 sh 之前，如 VERSION=v1.0.0 sh）：
#   VERSION   Release 标签，默认 latest（最新正式版）
#   KEY       与路由器相同的 base64 32 字节 PSK；省略时：已有配置则沿用，
#             全新安装则自动 genkey 并在结尾打印（需填到路由器 /etc/mtun.conf）
#   LISTEN    UDP 监听地址，默认 :8443
#   TUN       tun 设备名，默认 mtun0
#   ADDR      服务端 tun 地址，默认 10.8.0.2/24
#   MTU       默认 1360
#   OPEN_FW   auto|1|0：是否自动在已启用的 ufw / firewalld 放行 UDP 端口（默认 auto，不会启用防火墙）
#   REPO      GitHub 仓库，默认 Antillea/JI2
#
# 脚本做的事：按架构下载 Release 二进制并校验 sha256 -> 安装 /usr/local/bin/mtun、
# /usr/local/sbin/mtun-vps-netup.sh、/etc/systemd/system/mtun.service、
# /etc/mtun/server.env(0600)、/etc/sysctl.d/90-mtun.conf（放大 UDP socket 缓冲上限）
# -> daemon-reload -> enable --now -> 检查是否 active。
# 重复执行即升级：保留 server.env 里已有的 KEY/LISTEN/TUN/ADDR/MTU，旧二进制备份为 mtun.bak。

set -eu

REPO=${REPO:-Antillea/JI2}
VERSION=${VERSION:-latest}
OPEN_FW=${OPEN_FW:-auto}
PREFIX=${MTUN_INSTALL_ROOT:-} # 仅自动化测试使用；正式安装为空

BIN="$PREFIX/usr/local/bin/mtun"
NETUP="$PREFIX/usr/local/sbin/mtun-vps-netup.sh"
UNIT="$PREFIX/etc/systemd/system/mtun.service"
ENV_FILE="$PREFIX/etc/mtun/server.env"

say() { printf '%s\n' "$*"; }
die() { printf 'mtun-install: 错误: %s\n' "$*" >&2; exit 1; }

if [ -z "$PREFIX" ] && [ "$(id -u)" -ne 0 ]; then
	die "请以 root 运行（sudo -i 后再执行，或 sudo sh install.sh）"
fi
if ! command -v systemctl >/dev/null 2>&1; then
	die "未找到 systemctl：本脚本只支持 systemd 发行版（Debian/Ubuntu 等）"
fi

case "$(uname -m)" in
x86_64 | amd64) ARCH=amd64 ;;
aarch64 | arm64) ARCH=arm64 ;;
*) die "不支持的 CPU 架构 $(uname -m)：Release 仅提供 amd64 / arm64 二进制" ;;
esac

# ---------- 解析配置：显式环境变量 > server.env 已有值 > 默认值 ----------
OLD_KEY= OLD_LISTEN= OLD_TUN= OLD_ADDR= OLD_MTU=
if [ -f "$ENV_FILE" ]; then
	OLD_KEY=$(sed -n 's/^KEY=//p' "$ENV_FILE" | tail -n 1)
	OLD_LISTEN=$(sed -n 's/^LISTEN=//p' "$ENV_FILE" | tail -n 1)
	OLD_TUN=$(sed -n 's/^TUN=//p' "$ENV_FILE" | tail -n 1)
	OLD_ADDR=$(sed -n 's/^ADDR=//p' "$ENV_FILE" | tail -n 1)
	OLD_MTU=$(sed -n 's/^MTU=//p' "$ENV_FILE" | tail -n 1)
	[ "$OLD_KEY" = "${OLD_KEY#REPLACE-}" ] || OLD_KEY=
fi

KEY_IN=${KEY:-}
KEY=${KEY:-$OLD_KEY}
LISTEN=${LISTEN:-${OLD_LISTEN:-:8443}}
TUN=${TUN:-${OLD_TUN:-mtun0}}
ADDR=${ADDR:-${OLD_ADDR:-10.8.0.2/24}}
MTU=${MTU:-${OLD_MTU:-1360}}

case "$MTU" in '' | *[!0-9]*) die "MTU 必须是 576~1400 的整数（当前: $MTU）" ;; esac
[ "$MTU" -ge 576 ] && [ "$MTU" -le 1400 ] || die "MTU 必须是 576~1400 的整数（当前: $MTU）"
case "$LISTEN" in *:*) ;; *) die "LISTEN 需为 :端口 或 地址:端口形式（当前: $LISTEN）" ;; esac
PORT=${LISTEN##*:}
case "$PORT" in '' | *[!0-9]*) die "无法从 LISTEN=$LISTEN 解析端口" ;; esac
for _v in "$LISTEN" "$TUN" "$ADDR"; do
	printf '%s' "$_v" | grep -Eq '^[][A-Za-z0-9.:/_@-]+$' || die "配置值含非法字符: $_v（LISTEN/TUN/ADDR 仅允许字母、数字及 . : / _ - @ [ ]）"
done

if [ "$VERSION" = latest ]; then
	REL_BASE="https://github.com/$REPO/releases/latest/download"
else
	REL_BASE="https://github.com/$REPO/releases/download/$VERSION"
fi
ASSET="mtun-linux-$ARCH"

# 显式传入的 KEY 先校验，避免带着拼写错误还去下载/覆盖二进制
validate_key() { # 规范化并确认 base64 解码后恰为 32 字节
	KEY=$(printf '%s' "$1" | tr -d ' \t\r\n')
	kb=$(printf '%s' "$KEY" | base64 -d 2>/dev/null | wc -c | tr -d ' ')
	[ "$kb" = "32" ] || die "KEY 无效（base64 解码为 ${kb:-0} 字节，需要 32 字节；可用 'mtun genkey' 生成）"
}
if [ -n "$KEY_IN" ]; then
	validate_key "$KEY_IN"
fi

# ---------- 下载工具 ----------
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
	if command -v apt-get >/dev/null 2>&1; then
		say "未找到 curl/wget，尝试用 apt-get 安装 curl ..."
		DEBIAN_FRONTEND=noninteractive apt-get update -qq </dev/null >/dev/null 2>&1 || true
		DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends curl ca-certificates </dev/null >/dev/null 2>&1 || true
	fi
fi
command -v curl >/dev/null 2>&1 || command -v wget >/dev/null 2>&1 || die "需要 curl 或 wget 来下载二进制"

fetch() { # fetch URL DEST
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 3 --connect-timeout 15 --max-time 300 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -T 20 -O "$2" "$1"
	else
		return 127
	fi
}

TMP=$(mktemp -d 2>/dev/null || mktemp -d -t mtun.XXXXXX)
trap 'rm -rf "$TMP"' EXIT
trap 'rm -rf "$TMP"; exit 1' INT TERM HUP

say "下载 $ASSET ($VERSION) ..."
fetch "$REL_BASE/$ASSET" "$TMP/$ASSET" || die "下载失败: $REL_BASE/$ASSET（检查 VERSION 是否存在 / 网络与 DNS）"

if fetch "$REL_BASE/sha256sums.txt" "$TMP/sums" 2>/dev/null && [ -s "$TMP/sums" ]; then
	want=$(awk -v n="$ASSET" '$2 == n || $2 == ("*" n) { print $1; exit }' "$TMP/sums" 2>/dev/null || true)
	if [ -n "$want" ]; then
		got=$(sha256sum "$TMP/$ASSET" | awk '{ print $1 }')
		[ "$got" = "$want" ] || die "sha256 校验失败: $ASSET 期望 $want 实际 $got"
		say "sha256 校验通过 ($got)"
	else
		say "提示: sha256sums.txt 中无 $ASSET 的校验值，跳过校验" >&2
	fi
else
	say "提示: 未能下载 sha256sums.txt，跳过校验" >&2
fi

# ---------- 安装二进制 ----------
mkdir -p "$PREFIX/usr/local/bin" "$PREFIX/usr/local/sbin" "$PREFIX/etc/systemd/system" "$(dirname "$ENV_FILE")"
if [ -f "$BIN" ]; then
	cp -p "$BIN" "$BIN.bak"
fi
cp "$TMP/$ASSET" "$BIN.new"
chmod 0755 "$BIN.new"
mv -f "$BIN.new" "$BIN"

# ---------- KEY：沿用 / 传入 / 自动生成 ----------
KEY_SRC=set
if [ -z "$KEY_IN" ]; then
	if [ -n "$OLD_KEY" ]; then
		KEY_SRC=keep
		validate_key "$KEY"
	else
		KEY=$("$BIN" genkey) || die "mtun genkey 失败"
		KEY_SRC=gen
		validate_key "$KEY"
	fi
else
	validate_key "$KEY_IN"
fi

# ---------- 写入 server.env（0600） ----------
(
	umask 077
	cat >"$ENV_FILE" <<EOF
# managed by deploy/vps/install.sh
LISTEN=$LISTEN
KEY=$KEY
TUN=$TUN
ADDR=$ADDR
MTU=$MTU
EOF
)
chmod 0600 "$ENV_FILE"
chown root:root "$ENV_FILE" 2>/dev/null || true

# ---------- 写入 netup 脚本与 systemd unit（与同目录独立文件保持一致） ----------
cat >"$NETUP" <<'NETUP_EOF'
#!/bin/sh
# mtun-vps-netup.sh - VPS side: enable forwarding + NAT the tunnel subnet
# out of the default egress interface. Idempotent; run after mtun starts.

TUN=${TUN:-mtun0}
OUT=${OUT:-$(ip -4 route show default | awk 'NR==1{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')}
[ -n "$OUT" ] || { echo "mtun-vps-netup: cannot detect egress interface, set OUT="; exit 1; }

i=0
while ! ip link show dev "$TUN" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -gt 100 ] && { echo "mtun-vps-netup: tun $TUN not found"; exit 1; }
	sleep 0.1
done

sysctl -q -w net.ipv4.ip_forward=1

if command -v iptables >/dev/null 2>&1; then
	iptables -t nat -C POSTROUTING -s 10.8.0.0/24 -o "$OUT" -j MASQUERADE 2>/dev/null || \
		iptables -t nat -A POSTROUTING -s 10.8.0.0/24 -o "$OUT" -j MASQUERADE
	iptables -C FORWARD -i "$TUN" -o "$OUT" -j ACCEPT 2>/dev/null || \
		iptables -A FORWARD -i "$TUN" -o "$OUT" -j ACCEPT
	iptables -C FORWARD -i "$OUT" -o "$TUN" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT 2>/dev/null || \
		iptables -A FORWARD -i "$OUT" -o "$TUN" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
elif command -v nft >/dev/null 2>&1; then
	nft add table ip mtun 2>/dev/null
	nft 'add chain ip mtun post { type nat hook postrouting priority 110; policy accept; }' 2>/dev/null
	nft flush chain ip mtun post 2>/dev/null
	nft add rule ip mtun post oifname "$OUT" ip saddr 10.8.0.0/24 masquerade
	nft 'add chain ip mtun mtunfwd { type filter hook forward priority 0; policy accept; }' 2>/dev/null
	nft flush chain ip mtun mtunfwd 2>/dev/null
	nft add rule ip mtun mtunfwd iifname "$TUN" oifname "$OUT" accept
	nft add rule ip mtun mtunfwd iifname "$OUT" oifname "$TUN" ct state established,related accept
else
	echo "mtun-vps-netup: neither iptables nor nft found"
	exit 1
fi
NETUP_EOF
chmod 0755 "$NETUP"

cat >"$UNIT" <<'UNIT_EOF'
[Unit]
Description=mtun encrypted IP tunnel server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/etc/mtun/server.env
ExecStart=/usr/local/bin/mtun server -l ${LISTEN} -k ${KEY} -tun ${TUN} -addr ${ADDR} -mtu ${MTU}
ExecStartPost=/usr/local/sbin/mtun-vps-netup.sh
Restart=always
RestartSec=2
LimitNOFILE=65536
# Go runtime: keep memory tight on small VPS
Environment=GOGC=50
Environment=GOMEMLIMIT=32MiB

[Install]
WantedBy=multi-user.target
UNIT_EOF
chmod 0644 "$UNIT"

# ---------- 如防火墙已启用，放行 UDP 端口（默认不动未启用的防火墙） ----------
case "$OPEN_FW" in
0 | no | false) ;;
*)
	if command -v ufw >/dev/null 2>&1 && LC_ALL=C ufw status 2>/dev/null | grep -q '^Status: active'; then
		if ufw allow "$PORT/udp" >/dev/null 2>&1; then say "ufw: 已放行 $PORT/udp"; else say "提示: ufw 放行失败，请手动 ufw allow $PORT/udp" >&2; fi
	fi
	if command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		if firewall-cmd --permanent --add-port="$PORT/udp" >/dev/null 2>&1 && firewall-cmd --reload >/dev/null 2>&1; then
			say "firewalld: 已放行 $PORT/udp"
		else
			say "提示: firewalld 放行失败，请手动 firewall-cmd --permanent --add-port=$PORT/udp && firewall-cmd --reload" >&2
		fi
	fi
	;;
esac

# ---------- UDP socket buffer ceiling for the server's 4 MB buffers ----------
SYSCTL="$PREFIX/etc/sysctl.d/90-mtun.conf"
mkdir -p "$(dirname "$SYSCTL")"
cat >"$SYSCTL" <<'SYSCTL_EOF'
# mtun server sets 4 MB UDP socket buffers; the default rmem_max/wmem_max caps
# them, which shows up as Udp6RcvbufErrors / Udp6SndbufErrors in the console
net.core.rmem_max=4194304
net.core.wmem_max=4194304
SYSCTL_EOF
chmod 0644 "$SYSCTL"
if [ -z "$PREFIX" ]; then
	sysctl -q --system >/dev/null 2>&1 || sysctl -q -p "$SYSCTL" >/dev/null 2>&1 || say "提示: sysctl 应用失败，重启后由 systemd-sysctl 生效" >&2
fi

# ---------- 启动并检查 ----------
systemctl daemon-reload
systemctl enable mtun >/dev/null 2>&1 || say "提示: systemctl enable mtun 失败" >&2
systemctl restart mtun

i=0
while [ "$i" -lt 6 ]; do
	if systemctl is-active --quiet mtun; then break; fi
	i=$((i + 1))
	sleep 1
done

if ! systemctl is-active --quiet mtun; then
	say "mtun 启动失败，最近状态与日志：" >&2
	systemctl status mtun --no-pager -l 2>&1 | tail -n 25 >&2 || true
	journalctl -u mtun -n 25 --no-pager 2>&1 | tail -n 25 >&2 || true
	die "服务未处于 active，请根据上面的日志排查（常见：UDP $PORT 被占用、KEY 不合法）"
fi

# ---------- 完成摘要 ----------
say ""
say "mtun 已安装并启动 (linux/$ARCH, $VERSION)"
say "  二进制   $BIN"
say "  服务     mtun.service  active / enabled"
say "  监听     $LISTEN/udp   TUN=$TUN  ADDR=$ADDR  MTU=$MTU"
say "  配置     $ENV_FILE (0600)"
case "$KEY_SRC" in
gen)
	say "  KEY      $KEY"
	say "           ^ 本次自动生成，请把同一 KEY 填到路由器（/etc/mtun.conf 或 Web 控制台→隧道）"
	;;
keep) say "  KEY      沿用 server.env 原有值（未变）" ;;
set) say "  KEY      使用传入的 KEY" ;;
esac

say ""
say "路由器 /etc/mtun.conf 参考（SERVER 填 VPS 地址 + 端口 $PORT）："
V6=$(ip -6 -o addr show scope global 2>/dev/null | awk '{ print $4 }' | cut -d/ -f1 | head -n 1 || true)
V4=$(ip -4 -o addr show scope global 2>/dev/null | awk '{ print $4 }' | cut -d/ -f1 | head -n 1 || true)
[ -n "$V6" ] && say "  SERVER='[$V6]:$PORT'   # 经 IPv6"
[ -n "$V4" ] && say "  SERVER='$V4:$PORT'     # 经 IPv4"
say ""
say "提醒: 云厂商安全组 / 外部防火墙需放行 UDP $PORT 入站（只走 IPv6 时放行 IPv6 即可）。"
