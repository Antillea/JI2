# mtun — 极简加密 IP 隧道（TUN over UDP）

[![build](https://github.com/Antillea/JI2/actions/workflows/build.yml/badge.svg)](https://github.com/Antillea/JI2/actions/workflows/build.yml)
[![release](https://img.shields.io/github/v/release/Antillea/JI2)](https://github.com/Antillea/JI2/releases/latest)

> 面向极路由 2（MT7620A / 128MB / 16MB）等 OpenWrt 路由器与**任意地区 VPS** 的自研加密隧道。
> 一个静态二进制同时扮演客户端（路由器）和服务端（VPS），不限制 VPS 所在地区，支持 IPv4 / IPv6 地址。

## 目录

- [特性](#特性)
- [下载](#下载)
- [快速开始](#快速开始)
- [架构与数据流](#架构与数据流)
- [协议](#协议)
- [路由器部署](#路由器部署)
- [VPS 部署](#vps-部署)
- [验证清单](#验证清单)
- [Web 控制台](#web-控制台)
- [构建](#构建)
- [性能实测](#性能实测)
- [调优与已知限制](#调优与已知限制)
- [目录结构](#目录结构)

## 特性

| 维度 | 说明 |
|---|---|
| 传输 | UDP 到达 VPS（外层支持 IPv4 / IPv6），内层承载原始 IPv4 包 |
| 加密 | ChaCha20-Poly1305（RFC 8439），每方向独立密钥，64-bit 计数器 nonce；mipsle 路由器使用自带 `internal/soft` 实现（5×26-bit limb Poly1305；ChaCha20 核心、ChaCha20+XOR 融合循环与 Poly1305 多块循环为手写 MIPS32 汇编，Poly1305 用 MIPS32r2 `MADD` 乘加；对齐缓冲走字读写快路径），规避 Go 标准库在 mipsle 上回退到 64-bit 通用慢路径的问题；VPS（amd64/arm64 等非 MIPS 平台）自动切到 `x/crypto/chacha20poly1305` 的原生汇编实现，线格式完全一致 |
| 握手 | 1-RTT，PSK + 双向随机数，HMAC-SHA256 认证，密钥由握手随机数派生 |
| 抗重放 | 数据：2048 位环形窗口（按计数器取模定位，顺序包推进 O(1)，跳号只清空中间槽位）；握手：服务端按 `client_rand` 缓存 30 分钟，跨来源重放静默丢弃且不会顶替当前会话 |
| 抗探测 | v2 握手无固定类型字节、带随机长度填充；数据头/计数器按会话密钥掩码；握手包按来源限速（20 次突发 + 1 次/秒）；非法包与探测包一律静默丢弃 |
| 可观测性 | 进程内计数器（收发数据包、发送失败、重放/过旧、认证失败、无会话丢弃、TUN 写入失败、握手成功/超时、保活）每 5 秒原子快照到 `/tmp/mtun.stats`；Web 控制台汇总这些计数与 TUN 接口计数、内核 UDP/snmp 与 softnet 丢包、CPU 用户/系统/软中断分项、隧道进程 CPU 占比 |
| 热路径 | 零分配：每方向一个预分配缓冲区，`Seal/Open` 原地加解密 |
| 资源占用 | 真机实测 VmRSS ≈ **2.2–2.3 MB / 进程**（idle）；纯 Go 静态链接，无 cgo / 无 libc 依赖；含内嵌 Web 控制台的 mipsle 发布二进制约 **4.2 MB**（stripped） |
| 性能 | MT7620A 580MHz 真机：1360B 包 Seal/Open 约 **111 µs**（≈12.2 MB/s，较最初版本约 5 MB/s 提升 ~2.4×）；密码学上限 ≈ **49 Mbps 双向对称 / 98 Mbps 单向**，端到端实际受 Wi-Fi 转发与内核每包开销限制，见[性能实测](#性能实测) |

## 下载

预编译产物发布在 **[Releases](https://github.com/Antillea/JI2/releases/latest)**（每次打 `v*` tag 由 GitHub Actions 自动构建并发布）：

| 文件 | 用途 |
|---|---|
| `openwrt-25.12.7-ramips-mt7620-hiwifi_hc5761-squashfs-sysupgrade.bin` | HC5761 固件（带 2.4G/5G Wi-Fi、mtun 隧道与内嵌 Web 控制台） |
| `mtun-linux-mipsle` | 路由器 mipsle 静态二进制 |
| `mtun-linux-amd64` / `mtun-linux-arm64` | VPS 服务端二进制（任意地区 VPS 通用） |
| `sha256sums.txt` | 全部产物的 SHA256 校验值 |

首次刷机在 Breed 中更新固件；升级也可在 Web「系统设置」页或 SSH 下 `sysupgrade`。刷机前务必备份编程器固件 / EEPROM。

## 快速开始

1. **准备 VPS**：任意地区、可访问的 Linux VPS（Debian / Ubuntu 推荐），放行 UDP 端口（默认 `8443`）。按[VPS 部署](#vps-部署)执行一键安装，记下输出的 KEY 与 `SERVER`。
2. **刷写路由器固件**：从 [Releases](https://github.com/Antillea/JI2/releases/latest) 下载 `sysupgrade.bin`，按[路由器部署](#路由器部署)刷入；也可以按[固件构建](#构建)自行编译。
3. **配置隧道**：浏览器打开 `http://192.168.77.1/`（初始账号 `root` / 密码 `admin`），在「MTUN 隧道」页填入 VPS 的服务器地址与同一把 KEY 并保存；或编辑 `/etc/mtun.conf` 后执行 `/etc/init.d/mtun restart`。

## 架构与数据流

```
LAN 客户端 ──▶ br-lan ──(policy rule: lookup 200 / default dev mtun0)──▶ mtun0
                                                                      │
                                                        mtun client（UDP，SO_MARK=0x66）
                                                                      │  rule prio 50: fwmark → table 100
                                                                      ▼
                                                     物理 WAN ──▶ 任意地区 VPS（UDP :8443）
                                                                      │
                                                        mtun server ──▶ tun ──▶ MASQUERADE ──▶ Internet
```

- **table 100**：物理 WAN 的默认路由副本，只给打了 `SO_MARK` 的隧道外发 UDP 用
- **table 200**：默认路由走 `mtun0` + LAN 前缀 + 一条 `unreachable default metric 1000` 兜底。mtun 重启/挂掉时路由消失会命中 unreachable → 丢包，**不会回落到 WAN 直连泄漏**
- **rule**：`50: fwmark 0x66 lookup 100`，`100: lookup 200`
- **fw4**：脚本把 `mtun0` 加入 `wan` zone（获得 `lan→wan` forward 接受 + masq）
- **MSS clamp**：独立 nft 表 `ip mtun` 在 forward/mangle 钩子上把进隧道的 SYN MSS 设为 `MTU-40`
- **DNS**：把 dnsmasq 上游改成 `1.1.1.1 / 8.8.8.8`（`noresolv=1`），它们会经隧道由 VPS 出口去解析

## 协议

客户端优先使用 v2 线格式，服务端同时兼容旧版 v1 客户端：可以先升级 VPS 再升级路由器，也可以先升级路由器（新客户端在 v2 无响应时会自动回退到 v1，直到 VPS 升级完成）。

### v2（当前默认）

握手（UDP）：

```
C -> S  Hello2: [cr 16][HMAC 16][random padding 32..127]       64..159 B
S -> C  Reply2: [cr 16][sr 16][HMAC 16][random padding 32..127] 80..175 B
```

- `HMAC = HMAC(psk, "mtun-v2-hello" | cr | padding)[:16]`，Reply 为 `"mtun-v2-reply" | cr | sr | padding`
- 没有固定类型字节与固定包长；重传同一 Hello 时沿用相同随机数，服务端会复用并重发缓存的同一 Reply
- 派生：`key_c2s = HMAC(psk, "mtun-v2-c2s" | cr | sr)`，`key_s2c = HMAC(psk, "mtun-v2-s2c" | cr | sr)`；
  头部掩码 `mask_c2s = HMAC(psk, "mtun-v2-c2s-mask" | cr | sr)[:12]`（`s2c` 同理）
- 握手不校验时间戳，因此路由器时钟未同步也能立即建链；时钟全由隧道内 NTP 自行校准

数据包：

```
[v2 12B 掩码头][ciphertext + Poly1305 tag 16]
nonce = 0x00000000 || counter
```

- 12 字节头不再出现固定的 `0x03/0/0/0` 与明文计数器：前 4 字节为 `mask[0:4] XOR BE64(counter)[4:8]`，后 8 字节为 `mask[4:12] XOR BE64(counter)[0:8]`；包长不变，每包只多两次异或
- 空载荷数据包 = 传统 keepalive；v2 客户端发送带 `0x00` 标记 + 随机填充的 keepalive（1–32B），服务端原样加密回显；keepalive 间隔在 6–10 秒（8s 的 0.75–1.25 倍）之间随机
- 客户端约 26 秒（3×keepalive + 2s）未收到任何有效包 → 重新握手；服务端收到合法 Hello → 新会话替换旧会话
- 服务端只接受当前会话 peer 地址的数据包
- 服务端握手保护：同一 `cr` 从其他来源地址/端口或另一协议版本重放 → 静默丢弃且不替换当前会话；同一来源重传 → 返回缓存 Reply；`cr` 缓存 30 分钟（最多 1024 条），每来源握手令牌桶 20 次突发 + 1 次/秒

### 旧版 v1（仅兼容）

客户端仅在 v2 连续 2 次尝试无响应时回退到 v1，并在下次重握手时重新优先尝试 v2；服务端对 v1 使用相同的 `cr` 防重放与限速逻辑。v1 握手包固定为 33/49 字节并带 `0x01/0x02` 类型字节，数据头为 `[0x03][0][0][0][counter u64]`：

```
C -> S  Hello : [0x01][client_rand 16][HMAC(psk,"mtun-v1-hello"|client_rand)[:16]]         33 B
S -> C  Reply : [0x02][client_rand 16][server_rand 16][HMAC(psk,"mtun-v1-reply"|cr|sr)[:16]] 49 B
```

> **安全边界**：PSK 是静态的，不提供前向保密；KEY 泄漏等于隧道泄漏，请定期轮换。
> 生成的 KEY 必须是 32 字节随机数的 base64（用 `mtun genkey`）。
> v2 消除了固定包头/固定包长/固定心跳等明显指纹并补上了握手防重放，但没有做协议伪装（如 QUIC/TLS 仿真）或全流量填充。

## 路由器部署

### 刷写固件（推荐）

固件准备见[固件构建](#构建)，下载 `openwrt-25.12.7-ramips-mt7620-hiwifi_hc5761-squashfs-sysupgrade.bin` 后：

- **首次刷机**：在 Breed 中更新固件；升级也可在 Web「系统设置」页或 SSH 下 `sysupgrade`。刷机前务必备份编程器固件 / EEPROM，Breed 只写固件区并**保留 Bootloader + EEPROM**。
- **第一口登录**：刷完接 LAN 口（对应交换芯片 port 1 / 4 的那两个网口），浏览器打开 `http://192.168.77.1/` 或用 `ssh root@192.168.77.1`，账号 `root`，密码 `admin`，进去先改密码（Web「系统设置」页或 `passwd`）。改了 LAN 口/线序不通时，看是不是插到了 WAN 口。
- **Wi-Fi 默认值（每次启动兜底）**：`/etc/init.d/mtunwifi`（START=90，启动链接 `S90mtunwifi` 已预置在固件里）每次开机检查 `/etc/config/wireless`：没有 radio 时用 `/sbin/wifi config` 按真实 phy 生成 `radio0`（2.4G rt2800soc）和 `radio1`（5G mt76x0e），再把默认 SSID `OpenWrt` 改成 `MTUN` / `MTUN-5G`、密码 `mtun8888`（WPA2-PSK/AES）、`disabled=0`、国家码 `CN`，提交后 `wifi reload`。已经配置过（SSID 不是 `OpenWrt`）的无线配置不会被改动。**为什么不用 uci-defaults 兜底**：用 Breed 保留旧 overlay 刷机时，旧 overlay 里已执行过的 `/etc/uci-defaults/99-mtun` whiteout 会挡住新固件里的同名文件，首启脚本不会再跑，所以服务启动链接（`S15mtunmac`、`S90mtunwifi`、`S96mtunweb`、`S99mtun`）也在构建时直接预置。刷机后可在 Web「网络与无线」页修改 SSID、密码或单独关闭某个频段（保存后执行 `wifi reload`，无线客户端会短暂重连）。
- **KEY 不烤进镜像**：`/etc/mtun.conf` 是占位符，init 检测到占位符会记日志并保持空闲，不会出现「隧道没起但路由已黑」。填好 `SERVER`（VPS 的地址 + 端口）和同一把 KEY 后 `/etc/init.d/mtun restart`。
- **underlay 必须真的有 IPv6**：固件默认按 IPv6 underlay 设计，WAN 只配 IPv4 DHCP 不够，`wan6` 要在 `eth0.2` 上通过 DHCPv6/RA 拿到全球 IPv6，否则 mtun 拨不上 `[VPS-v6]:8443`。刷完先跑 `ip -6 addr show dev eth0.2` 和 `ip -6 route` 确认有全球地址和默认路由；上游光猫不给 IPv6 时先让光猫桥接/放行 IPv6。使用 IPv4 地址的 VPS 时在 `SERVER` 中直接填 `IPv4:port` 即可。
- **LAN IPv4-only**：`lan` 不配 IPv6、不跑 RA/DHCPv6 服务，客户端不会有全球 v6 地址，不存在 v6 直连泄漏面。无线客户端桥接进同一个 `lan`，同样只有 IPv4，出站走 mtun 隧道。
- **固定 WAN MAC（必读）**：HC5761 的 factory 分区没有有效的出厂 MAC，内核每次启动都会给 `eth0` 随机分配一个 MAC；这会导致 DHCP 租约变化、IPv6 EUI-64 地址变化，并使上级路由按 MAC 的 IPv6 放行规则失效（隧道随即握手失败、LAN 没出口）。固件通过两层固定为 **`36:ca:30:99:0b:39`**：默认 `/etc/config/network` 的 `wan` / `wan6` 都写了 `option macaddr`；`/etc/init.d/mtunmac`（START=15，早于 `S20network`）每次启动时 `ip link set dev eth0 address` 固定基接口（`eth0.1`/`eth0.2`/`br-lan` 由 netifd 随后创建并继承），若 overlay 里旧配置缺 `macaddr` 会补写并 `uci commit network`。如果上级路由器改了 IPv6 放行白名单，必须同步改这个 MAC 以及网络配置里的 `macaddr`。
- **OpenWrt 分区表**：`u-boot 0x30000 / hw_panic 0x10000 / factory 0x10000 / firmware 0xf70000@0x50000 / oem / bdinfo / backup`，`IMAGE_SIZE 15808k`；无线 phy `path` 不写死，首启按实际 phy 生成。动手前按 Padavan 的 mtd 编号整片备份。

### 已有 OpenWrt 手动部署

固件需要包含：`kmod-tun`、`ip-full`、`nftables`/`firewall4`（默认）、`dropbear`、`dnsmasq`。
需要 Wi-Fi 时还要 `wpad-basic-mbedtls`、`hostapd-common`、`wifi-scripts`、`iw`、`wireless-regdb`、`kmod-mac80211`、`kmod-rt2800-soc`（2.4G）与 `kmod-mt76x0e`（5G，含 `kmod-mt76-core` 等依赖）。
用 ImageBuilder 时把 `kmod-tun ip-full` 加进 `PACKAGES`。

> 推荐直接用 `deploy/build-firmware.sh` 一步出镜像（见[固件构建](#构建)）。下面的手工 scp 路线只适合**在已有 OpenWrt 上更新程序/脚本**：`deploy/openwrt/files/` 现在含整套 `/etc/config/*` 与 `/etc/shadow`，往正在跑的系统整目录覆盖会改掉它的网络/防火墙/密码，请只挑需要的文件传。

```bash
# 1. 传文件
scp dist/mtun-linux-mipsle          root@192.168.77.1:/usr/bin/mtun
scp -r deploy/openwrt/files/*        root@192.168.77.1:/

# 2. 权限
ssh root@192.168.77.1 '
  chmod +x /usr/bin/mtun /etc/init.d/mtun /usr/local/sbin/mtun-netup.sh /etc/hotplug.d/iface/90-mtun
'

# 3. 生成密钥（记下来，两边用同一把）
ssh root@192.168.77.1 '/usr/bin/mtun genkey'

# 4. 编辑 /etc/mtun.conf 填入 SERVER 与 KEY

# 5. 启动并开机自启
ssh root@192.168.77.1 '
  /etc/init.d/mtun enable
  /etc/init.d/mtun start
'

# 6. DNS 全部走隧道（可选但推荐，避免使用运营商 DNS）
ssh root@192.168.77.1 '
  uci set dhcp.@dnsmasq[0].noresolv=1
  uci -q delete dhcp.@dnsmasq[0].server
  uci add_list dhcp.@dnsmasq[0].server=1.1.1.1
  uci add_list dhcp.@dnsmasq[0].server=8.8.8.8
  uci commit dhcp && /etc/init.d/dnsmasq restart
'
```

`mtun` 运行时需要 root（创建 tun、SO_MARK、改路由），procd 默认以 root 启动。

## VPS 部署

### 一键安装 / 升级（推荐）

在任意地区的 VPS 上以 root 执行（Debian / Ubuntu，systemd）：

```bash
curl -fsSL https://raw.githubusercontent.com/Antillea/JI2/main/deploy/vps/install.sh | sh
```

- 自动识别架构（`x86_64` → `amd64`，`aarch64` → `arm64`），从 Releases 下载对应二进制并对照 `sha256sums.txt` 校验。
- KEY：未指定时，已有 `/etc/mtun/server.env` 则沿用；全新安装自动 `mtun genkey` 并在结尾打印，照抄到路由器 `/etc/mtun.conf` 即可。也可显式指定：`| KEY='<base64>' sh`。
- 锁定版本：`| VERSION=v1.0.0 sh`（默认 `latest`，即最新正式版）。
- 重复执行即升级：保留 `server.env` 里已有的 `KEY/LISTEN/TUN/ADDR/MTU`，旧二进制备份为 `/usr/local/bin/mtun.bak`。
- 安装 `/usr/local/bin/mtun`、`/usr/local/sbin/mtun-vps-netup.sh`、`/etc/systemd/system/mtun.service`、`/etc/mtun/server.env`（0600）、`/etc/sysctl.d/90-mtun.conf`（`net.core.rmem_max/wmem_max=4194304`，让服务端 4 MB UDP 缓冲生效），`daemon-reload` → `enable` → `restart` 并确认服务处于 active；失败时打印状态与最近日志。
- amd64 / arm64 上 `mtun` 自动使用 `x/crypto/chacha20poly1305` 的原生汇编实现（路由器 mipsle 仍用手写汇编的 `internal/soft`），两端线格式一致，握手与现有客户端完全兼容。
- 已启用的 `ufw` / `firewalld` 会自动放行 UDP 端口（不会主动启用防火墙，`OPEN_FW=0` 可关闭该行为）。
- 结束后打印可直接填进路由器 `/etc/mtun.conf` 的 `SERVER='[IPv6]:8443'` 与 `SERVER='IPv4:8443'` 两种写法。

可覆盖的环境变量：`VERSION`、`KEY`、`LISTEN`（默认 `:8443`）、`TUN`（`mtun0`）、`ADDR`（`10.8.0.2/24`）、`MTU`（`1360`）、`OPEN_FW`（`auto|1|0`）、`REPO`（默认 `Antillea/JI2`）。

> 云厂商安全组 / 外部防火墙仍需放行 **UDP 8443**（只走 IPv6 时放行 IPv6 入站即可）。脚本只处理本机已启用的软件防火墙。

### 手动部署（等价步骤）

```bash
scp dist/mtun-linux-amd64            root@VPS:/usr/local/bin/mtun
scp deploy/vps/mtun.service          root@VPS:/etc/systemd/system/mtun.service
scp deploy/vps/mtun-vps-netup.sh     root@VPS:/usr/local/sbin/mtun-vps-netup.sh
ssh root@VPS '
  chmod +x /usr/local/bin/mtun /usr/local/sbin/mtun-vps-netup.sh
  mkdir -p /etc/mtun
  cat > /etc/mtun/server.env <<EOF
LISTEN=:8443
KEY=<与路由器相同的 base64 KEY>
TUN=mtun0
ADDR=10.8.0.2/24
MTU=1360
EOF
  chmod 600 /etc/mtun/server.env
  printf "net.core.rmem_max=4194304\nnet.core.wmem_max=4194304\n" > /etc/sysctl.d/90-mtun.conf
  sysctl -q --system 2>/dev/null || sysctl -q -p /etc/sysctl.d/90-mtun.conf || true
  systemctl daemon-reload
  systemctl enable --now mtun
  systemctl status mtun --no-pager
'
```

注意：

- 云厂商安全组 / 防火墙放行 **UDP 8443**（如只用 IPv6 入站，仅放行 IPv6 即可）
- `ListenUDP("udp", ":8443")` 在 Linux 上是双栈（`[::]:8443` 同时收 IPv4 映射地址）
- 脚本用 `iptables`（存在时）或 `nft` 添加 `10.8.0.0/24` 的 MASQUERADE 与 FORWARD 放行

## 验证清单

```bash
# 路由器
logread | grep mtun                 # 应看到 session established with server ...
ip rule                             # 50: fwmark 0x66 lookup 100 / 100: lookup 200
ip route show table 200             # default dev mtun0 metric 10 + unreachable metric 1000
ip route show table 100             # WAN 默认路由副本
nft list table ip mtun              # MSS clamp 规则
iw dev                              # Wi-Fi：应看到 wlan0（2.4G）/ wlan1（5G）
wifi status                         # 两个 iface 均为 up，SSID MTUN / MTUN-5G

# LAN 客户端
curl -4 https://ifconfig.me         # 应显示 VPS 的出口 IP
curl -6 https://ifconfig.me         # 应失败（LAN 不下发 IPv6，无泄漏面）

# WAN 侧确认没有明文旁路（在路由器上抓物理 WAN 口）
tcpdump -ni <wan-if> udp port 8443   # 正常加密封装
tcpdump -ni <wan-if> tcp             # 除隧道 UDP 外不应有客户端流量
```

## Web 控制台

`mtun` 二进制自带一套单页控制台（`webui/` 通过 `//go:embed` 打进二进制），不依赖 LuCI/uhttpd/rpcd，也不需要额外的 CGI 或静态文件目录。服务由 `/etc/init.d/mtunweb` 拉起（procd 守护，崩溃自动重启）：

```
/usr/bin/mtun web -listen :80 -conf /etc/mtun.conf -shadow /etc/shadow
```

刷完固件后直接访问 **`http://192.168.77.1/`**，用 root 密码（出厂 `admin`）登录即可；SSH 与 Web 密码共用 `/etc/shadow`，任一边修改另一边立即生效。

### 界面预览

> 截图来自 `webui-src` 的离线预览构建（合成数据、零网络），不含真实配置；登录页默认显示 `JI2`，在系统设置自定义控制台名称后，顶栏、登录页、浏览器标签标题与站点图标会同步更新。

| 登录（浅色） | 登录（深色） |
|---|---|
| ![登录 浅色](docs/screenshots/login-light.png) | ![登录 深色](docs/screenshots/login-dark.png) |

| 概览（浅色） | 概览（深色） |
|---|---|
| ![概览 浅色](docs/screenshots/overview-light.png) | ![概览 深色](docs/screenshots/overview-dark.png) |

| 网络终端 | 网络与无线 |
|---|---|
| ![网络终端](docs/screenshots/clients.png) | ![网络配置](docs/screenshots/network.png) |

| 无线配置 | MTUN 隧道 |
|---|---|
| ![无线配置](docs/screenshots/wireless.png) | ![隧道配置](docs/screenshots/tunnel.png) |

| 系统日志 | 系统设置 |
|---|---|
| ![系统日志](docs/screenshots/logs.png) | ![系统设置](docs/screenshots/system.png) |

| 移动端概览 |
|---|
| ![移动端概览](docs/screenshots/mobile-overview.png) |

### 功能页

- **网络概览**：设备型号与运行时间、WAN IPv4/IPv6、CPU 与内存、LAN 网关、隧道运行状态与累计流量、**MTUN 实时吞吐**（后端每秒采样 TUN 接口累计字节并保留近 15 分钟 1 秒粒度历史（900 点），刷新页面后由 `/api/rates` 取回；没有历史样本时显示「暂无采样」）、近期活动终端、无线与 LAN、底层链路/策略路由/策略规则状态、系统资源、最近一条 `mtun:` 日志；仅在页面可见时每 5 秒轮询。
- **网络终端**：合并 `/tmp/dhcp.leases` 与 `/proc/net/arp`，按 UCI 中的 LAN 接口与 LAN 网段过滤（WAN 口上的上级网络设备不计入），列出主机名、IP、MAC、近期活动状态与租约剩余；支持全部/近期活动/未活动筛选、搜索与终端详情弹窗；15 秒轮询。
- **网络与无线**：有线网络：主机名、LAN IP/掩码、DHCP 起始偏移与数量、上游 DNS（写 UCI 后重载，LAN 变更前二次确认）；无线配置：2.4G / 5G 各自的启用开关、SSID、新密码（留空保留现有密钥）、信道、频宽、发射功率，后端校验后 `uci commit wireless` + `wifi reload`。
- **MTUN 隧道**：顶部状态卡集中展示运行状态/运行时间、底层链路/策略路由/策略规则健康、远端服务器/接口/地址/MTU；实时吞吐曲线（1 秒粒度 TUN 字节差，近 15 分钟）与接收/发送累计；启动/停止/重启服务、重建路由与检查连接（服务器 IP、出口 IP、路由、策略，出口直连会给出警告，结果单独成卡）；隧道参数按远端连接/隧道接口/策略路由分组：TUN 接口自动识别且只读，TUN 地址、MTU、路由标记为下拉预设（当前配置值始终保留在选项内），LAN 接口由后端读取 `/sys/class/net` 自动识别生成下拉（`GET /api/tunnel` 返回 `interfaces`）；仅服务器地址（裸 IPv6 保存时自动补方括号）与共享密钥需手动输入，留空密钥不修改，生成新 PSK 保存前不生效；运行计数按接口统计（接收/发送对照）、隧道进程、系统 UDP 三块展示，非零错误/丢弃计数以告警色标出；页面可见时每 5 秒轮询状态。
- **系统日志**：`logread` 实时查看（100/200/500 行）、按级别筛选、关键字搜索（在现有接口执行）。
- **系统设置**：控制台名称（显示在桌面顶栏左上角、移动端顶部、登录页、浏览器标签标题与站点图标；最多 16 个字符，留空保存恢复默认 `JI2`；写入 UCI `system.@system[0].ji2_title`，不重启任何服务）；设备信息（型号/固件/内核/架构/CPU 核数/内存/Overlay/运行时间/管理地址）；修改 root 密码（同步 SSH 与 Web）；系统维护（重启设备、重新连接 WAN、重载防火墙、重启 dnsmasq、重载网络、重启 MTUN）；退出管理会话；主题切换。

> 顶栏右侧按钮切换浅色/深色主题（`localStorage` 记住选择，由 `/theme.js` 在首屏绘制前写入 `dark` 类避免闪烁）；移动端为底部主导航 + 顶部玻璃栏，窄至 320px 不出现横向滚动。

### 实现与安全要点

- **默认只监听 :80 且只允许私网/环回来源**（`192.168.0.0/16`、`10/8`、`172.16/12`、`fc00::/7`、链路本地、`127/8`），公网来源直接 403；需要改端口用 `mtun web -listen`。
- **鉴权**：`/etc/shadow` 里的 SHA-512 crypt 哈希在进程内校验（`go-crypt`，不再依赖 shell 的 `mkpasswd`）；登录成功发 `mtunweb` 会话 Cookie（`HttpOnly; SameSite=Strict`，12 小时滑动过期）；所有非 GET 接口要求 `X-CSRF-Token` 头与会话绑定；同一 IP 连续失败 5 次锁定 60 秒并叠加 400 ms 延迟；改密码后踢掉其它会话。
- **界面**：沿用 HomeLab OS 的既有视觉（源码在 `webui-src/`，MIT，见 `webui-src/NOTICE.txt`）：固定顶栏 + 50px 图标侧栏 + 328px 粘性详情栏，卡片用 1px 发丝边框与统一圆角；深/浅色两套主题令牌；移动端为底部主导航与玻璃顶栏，412px 与 320px 下均无横向滚动。登录页为独立品牌卡（首字标识 + 控制台名称 + 密码显示/隐藏 + 错误提示 + 主题切换，凭据不落盘）；状态先行：概览把线路、隧道、吞吐与策略状态放在首屏；速率曲线只画真实采样（TUN 累计字节差，后端每秒采样 1 次、保留近 15 分钟，刷新不丢历史），没有历史样本时显示「暂无采样」，拿不到的数据一律显示横杠，不伪造 WAN 速率或逐设备流量。
- **前端无外部依赖、无内联脚本**：`webui/` 只有 `index.html + app.css + theme.js + app.js + favicon.svg` 五个白名单文件，由 `webui-src/`（Preact + Tailwind，源码独立保存）构建后用 `webui-src/tools/package.py` 生成；产物不含外部 CDN/字体/图片，也不含演示数据与模拟接口（打包脚本与 `go test` 都会校验），响应头带严格 CSP（`default-src 'self'`）、`X-Frame-Options: DENY`、`nosniff`、`no-referrer`。
- **为小闪存瘦身**：不用 `net/http`，换成自写的极简 HTTP/1.1 服务端（`httpsrv.go`：请求行/头部上限、Content-Length 上限 64 KB、超时、keep-alive、HEAD、100-continue、panic 恢复）；JSON 用 `jsonmini.go` 替代 `encoding/json`；出口探测走裸 TCP 的 HTTP/1.1 GET（`dnsmini.go` 附带 A/AAAA 的 UDP 存根解析）。这样 mipsle 二进制从「直接引 net/http + encoding/json」的 8.9 MB 降到约 **4.2 MB**（含本套控制台），启动后常驻 RSS 约 8 MB。
- **控制台不给隧道添乱**：`/api/status` 的 `uci` / `ubus` / `ip` / `logread` 输出按 argv 做 TTL 缓存（配置类 5 分钟，动态路由/接口/日志 15 秒；保存配置或执行操作后立即清空），直接读 `procfs/sysfs` 的小文件（CPU/内存/接口计数等）仍每次现读。真机实测：概览页 5 秒轮询时，单次状态请求 CPU 从约 **500 ms** 降到约 **200 ms**（`mtun web` 进程单核占用约 10% → 4.4%）；netup 看门狗由 3 秒改为 10 秒一次。吞吐历史由 `mtun web` 内的采样 goroutine 每秒读取两个 TUN sysfs 计数器维护（真机实测常驻额外 CPU 约 **0.2%** 单核），页面仍每 5 秒增量拉取 `/api/rates`（约 5 ms CPU/次），把曲线密度从 5 秒提升到 1 秒且刷新后可直接看到历史；没有直接把 `/api/status` 提到 1 秒轮询（其单次约 77 ms CPU）。
- **UDP 缓冲**：设备 `/etc/sysctl.conf`（固件已内置）与 VPS 端 `/etc/sysctl.d/90-mtun.conf`（`install.sh` 写入）把 `net.core.rmem_max`/`wmem_max` 提升到 1 MB / 4 MB。设备默认仅 180 KB，`mtun` 申请的 1 MB 缓冲会被内核截断；实测约 5 Mbps 下载时 `Udp6RcvbufErrors` 每 15 秒增长 **373–1044**（约 4–10% 入包被丢），提升后同负载下为 **0**。
- **接口**（全部 JSON，除静态资源、`GET /api/auth` 与 `GET /api/brand` 外均需会话）：`GET /api/auth`、`GET /api/brand`（无需登录，返回控制台名称供登录页、顶栏、浏览器标题与站点图标使用）、`POST /api/login`、`POST /api/logout`、`GET /api/status`、`GET /api/rates?since=`（1 秒粒度吞吐历史/增量）、`GET|POST /api/tunnel`、`POST /api/tunnel/action`（`genkey`/`test`/`start`/`restart`/`stop`/`netup`）、`GET|POST /api/network`、`GET|POST /api/wireless`（读取 2.4G/5G 频段并保存 SSID/密码/启停/信道/频宽/发射功率，校验后 `uci commit wireless` + `/sbin/wifi reload`）、`GET /api/clients`（仅返回 LAN 接口/网段内的终端）、`GET /api/logs?lines=&q=`、`POST /api/system/brand`（保存控制台名称，校验 1–16 个字符并折叠空白，留空即重置）、`POST /api/system/password`、`POST /api/system/action`（`reboot`/`restart_wan`/`reload_firewall`/`restart_dnsmasq`/`reload_network`/`restart_mtun`）。
- **单二进制内嵌**：`webui/` 改完重新 `go build` 即生效。前端源码在 `webui-src/`：`npm ci` → `npm run typecheck` → `npm run build:production` → `python tools/package.py`（预览构建 `npm run build:preview` 只用于本地浏览器测试，产物在 `dist-demo/`，不会进 `webui/`）。`go test ./...` 覆盖配置校验、登录/CSRF/锁定、改密、网络保存、无线读取/保存与校验、客户端/日志、静态资源头与产物纯净度、mini HTTP/JSON/DNS 等。
- **未配置隧道时**：页面正常可用，顶部状态显示「隧道 未配置」，隧道页提示填写 SERVER 与 KEY（占位符不会被当成有效配置）。

## 构建

### 本地编译

需要 Go ≥ 1.26（`go.mod` 声明；本仓库用 1.27.5 验证）。

```bash
export GOPROXY=https://goproxy.cn,direct

# 路由器：MIPS32r2 小端，软浮点，静态链接
GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 \
  go build -trimpath -buildvcs=false -ldflags "-s -w" -o dist/mtun-linux-mipsle .

# VPS（按需选 amd64 / arm64）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -buildvcs=false -ldflags "-s -w" -o dist/mtun-linux-amd64 .
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -buildvcs=false -ldflags "-s -w" -o dist/mtun-linux-arm64 .

go test ./...
```

### GitHub Actions 云端构建

仓库里已经带了 `.github/workflows/build.yml`，不需要本地装 Go、WSL 或 ImageBuilder：

| Job | 触发 | 产物 |
|---|---|---|
| `test-and-bins` | push 到 `main` / 手动 | `gofmt` + `go vet` + 单测；交叉编译 `mtun-linux-{mipsle,amd64,arm64}` |
| `firmware` | push / 手动 | 默认固件（带 2.4G/5G Wi-Fi；无 LuCI / 无 USB / 无 PPPoE），artifact `firmware-hiwifi-hc5761-25.12.7` |
| `release` | 推送 `v*` tag | 汇总固件与三平台二进制，生成 `sha256sums.txt` 并发布 GitHub Release |

```bash
# 本目录已经 git init 并提交（分支 main），只需在 GitHub 新建一个空仓库，然后：
git remote add origin https://github.com/<你的账号>/<仓库名>.git
git push -u origin main
```

- 仓库为 `https://github.com/Antillea/JI2`。推送到 `main` 会自动运行 `test-and-bins`（gofmt/vet/单测 + 三平台交叉编译）与 `firmware`；在 **Actions** 页的 run 底部 **Artifacts** 也能下载 `firmware-hiwifi-hc5761-25.12.7` 和 `mtun-binaries`（需登录 GitHub，默认约 90 天过期）。
- 发布正式版本：`git tag v1.0.0 && git push origin v1.0.0`，`release` job 会自动把固件、二进制和 `sha256sums.txt` 上传到 **Releases**，下载页面为 `https://github.com/Antillea/JI2/releases/latest`。也可以手动运行 workflow（`workflow_dispatch`）只构建产物。
- 默认构建已含 Wi-Fi；需要不带无线驱动的最简镜像时本地执行 `KEEP_WIFI=0 sh deploy/build-firmware.sh`。
- 推送使用 HTTPS 时需要 GitHub 登录凭据（Windows Git Credential Manager 会弹窗，或用 PAT / SSH key）。注意不要把任何 token 写进仓库文件。
- 每次 run 的日志会包含 `make info` 的真实默认包列表，可直接核对精简包名单和体积。

### 固件构建（ImageBuilder）

`deploy/build-firmware.sh` 生成的是**隧道网关**极简镜像：LAN 固定 `192.168.77.1`、WAN 走 DHCP、LAN 仅 IPv4，并默认保留 2.4G/5G Wi-Fi 发射（给手机等无线设备用）。

**mtun 不进 OpenWrt 的包构建系统**：它是 `CGO_ENABLED=0` 的静态 Go 二进制，直接交叉编译后用 ImageBuilder 的 `FILES=` 原样塞进固件 rootfs，OpenWrt 侧只需要补 `kmod-tun`（虚构 tun 设备）和 `ip-full`（策略路由/ip rule）两个官方包；内核、驱动、固件本身不必自己编译。VPS 侧的程序与固件完全无关。

```
固件 rootfs 内                    来源 / 作用
/usr/bin/mtun                     dist/mtun-linux-mipsle  (0755，内嵌 Web 控制台)
/etc/init.d/mtun                  procd 服务，占位符 KEY/SERVER 时拒绝启动
/etc/init.d/mtunweb               procd 服务：mtun web -listen :80（仅 LAN 的控制台）
/etc/init.d/mtunmac               S15 启动：固定 eth0/WAN MAC 为 36:ca:30:99:0b:39，并确保 wan/wan6 配置了 macaddr
/etc/init.d/mtunwifi              每次启动确保无线配置存在：首次按真实 phy 生成并写默认 SSID/密码
/etc/mtun.conf                    0600，SERVER/KEY 占位符（刷后填）
/etc/hotplug.d/iface/90-mtun      WAN 重拨后重建策略路由
/usr/local/sbin/mtun-netup.sh     table 100/200 + ip rule + MSS + fw4 zone
/etc/uci-defaults/99-mtun         首启：强制 LAN IP、enable 服务、收紧权限
/etc/config/network               switch VLAN（LAN=口1/4，WAN=口0）、LAN 192.168.77.1、WAN DHCP、wan6 DHCPv6、固定 WAN MAC
/etc/config/dhcp                  dnsmasq：DHCPv4 + 无上游 resolv，DNS 走 1.1.1.1/1.0.0.1（经隧道）
/etc/config/firewall              lan/wan 两个 zone，mtun0 纳入 wan（masq），放行 WAN ICMPv6
/etc/config/system                主机名 mtun、Asia/Shanghai、NTP
/etc/config/dropbear              SSH（22）
/etc/shadow                       0600，root 初始密码 admin（SHA-512 hash）
```

在 Linux x86_64（WSL2 / 容器 / 虚拟机）执行：

```bash
sh deploy/build-firmware.sh              # 默认：带 2.4G/5G Wi-Fi；无 LuCI / 无 USB / 无 PPPoE
KEEP_WIFI=0 sh deploy/build-firmware.sh  # 更极简：连无线驱动也不带
EXTRA_PACKAGES="tcpdump" sh deploy/build-firmware.sh
```

默认会从 profile 包里剔除（`-包名` 过滤，实际名单以脚本里 `make info` 打印为准）：

- **管理面**：`luci*`、`uhttpd`、`rpcd` → 不装 LuCI/uhttpd/rpcd；管理界面改由 `mtun` 内嵌的极简 Web 控制台提供（`mtun web`，只监听 :80，仅 LAN 可访问）
- **无线**：**默认保留** `wpad-basic-mbedtls`、`hostapd-common`、`wifi-scripts`、`iw`、`wireless-regdb`、`kmod-mac80211`/`kmod-cfg80211`、`kmod-rt2800-soc`（MT7620 内置 2.4G）、`kmod-mt76x0e`（5G MT7610E）及 `kmod-crypto-*` 等依赖；`KEEP_WIFI=0` 时整组剔除（`swconfig` 始终保留，交换机 VLAN 需要它）
- **外设**：`kmod-usb-core/kmod-usb2/kmod-usb-ohci`、`kmod-mmc-mtk`（USB/SD 槽用不上）
- **IPv6 服务端**：`odhcpd-ipv6only`（LAN 不下发 v6，只有 WAN 的 `odhcp6c` 作为隧道 underlay 保留）
- **拨号**：`ppp`、`ppp-mod-pppoe`（WAN 是 DHCP 用不到）
- `kmod-nft-offload`（在剔除列表里但会被依赖拉回，仍占 3 个小包；配置未启用 flow offloading）

只额外加 `kmod-tun ip-full`。开机常驻服务：`procd`、`ubusd`、`netifd`、`udhcpc`/`odhcp6c`（WAN 租约）、`firewall4(nftables)`、`dnsmasq`、`dropbear`、`wpad`（hostapd，2.4G+5G AP）、`mtun`（+10s 一次的 netup 看门狗）、`mtun web`（内嵌控制台，约 8 MB RSS）、`sysntpd`；没有 LuCI/uhttpd、RA、PPP。

**体积（实测）**：带 Wi-Fi 与内嵌 Web 控制台的 `sysupgrade.bin` 约 **7.7 MB**，共 **111 个包**（含 `wpad-basic-mbedtls`/`hostapd-common`/`wifi-scripts`/`iw`/`wireless-regdb`/`kmod-mt76x0e`/`kmod-rt2800-soc`，无 LuCI/uhttpd/rpcd/usb/ppp/odhcpd）；精确字节数与 SHA256 见 [Releases](https://github.com/Antillea/JI2/releases/latest) 的 `sha256sums.txt`。实机 `/overlay` 可用约 8 MB 以上，空间仍充足。脚本会在构建前 `make info PROFILE=hiwifi_hc5761` 打印真实默认包列表；如果 `-包名` 与实际不符（只是没删掉，不会报错）以那份列表为准调整 `STRIP`。

## 性能实测

MT7620A / MIPS 24KEc 580MHz，Padavan 3.4 内核上直接跑 mipsle 二进制；单包 1360 字节，数字为路由器上实测（`go test -c` 交叉编译的测试程序）：

| 项目 | 耗时/包 | 吞吐 |
|---|---|---|
| 标准库 `x/crypto/chacha20poly1305` Seal+Open | 848 µs | 1.60 MB/s（≈12.8 Mbps 双向） |
| **本实现 `internal/soft` Seal / Open（单方向，getrusage 计时）** | **≈111 µs / ≈112 µs** | **≈12.2 MB/s / ≈12.2 MB/s** |
| 本实现 Seal+Open 合计（初版约 2×270 µs） | **≈222 µs** | **≈4.9 MB/s（≈49 Mbps 双向 / ≈98 Mbps 单向）** |
| 其中：标准库 ChaCha20 流 | 273–292 µs | 4.7–5.0 MB/s |
| 其中：手写展开 ChaCha20 流（20 轮） | 137 µs | 9.9 MB/s |
| 其中：标准库 Poly1305（1376B） | 134–144 µs | 9.5–10.2 MB/s |
| 其中：手写 32-bit Poly1305（1376B） | 81–88 µs | 15.6–17.0 MB/s |
| 标准库 AES-128-GCM（对照） | 1670 µs | 0.81 MB/s（纯 Go 表查表，更慢） |
| 进程 VmRSS / 二进制大小 | — | 2.2–2.3 MB / 2.8 MB |

> 表中细分项为初版测量；当前 mipsle 版的 ChaCha20 核心、融合 XOR 循环与 Poly1305 多块循环均为手写 MIPS32 汇编（Poly1305 用 `MADD` 乘加），合计性能见上面两行。

> 密码学上限由单核 CPU 决定；加上 TUN/UDP 系统调用与调度后，实际端到端吞吐受 Wi-Fi 转发与内核每包开销限制（真机满载实测：路由器 `mtun client` 约 68% 单核，其中用户态约 23–26%、内核约 44%；进程内分布为系统调用/内核转发约 70%、用户态加密与运行时约 25%）。500MHz 级 MIPS 软加密的上限大致就在这一档；多轮优化后密码学吞吐较最初提升 ~2.4×，整机同流量下 `mtun` CPU 累计下降约 10–15%，饱和吞吐提升约 5–15%（Wi-Fi 与主机背景流量会造成 ±10% 波动）。空闲时整机约 8% busy、`mtun` 约 2% 单核。新增统计显示：750 KB/s 限速下载（设备侧 ~7.5 Mbps）时 `rx/tx_errors`、`rx_replay`、`rx_auth_fail`、`tun_write_err` 均为 0，内核 UDP 与 softnet 丢包为 0。

复现方法见 `cmd/cryptobench`（对照基准）与 `mtun_test.go` 里的 `BenchmarkSealOpen`。

## 调优与已知限制

| 项 | 说明 |
|---|---|
| 吞吐预期 | 密码学实测上限 ≈ 49 Mbps 双向对称 / 98 Mbps 单向；端到端实际受 Wi-Fi 转发与内核每包开销限制（约 70% 单核对应 6–8 Mbps 设备吞吐） |
| 下一步优化 1 | TUN `IFF_VNET_HDR` + GSO/TSO 大包合并，把每包 syscall 降一个数量级（需内核支持；外网 MTU 与分片风险较高） |
| 下一步优化 2 | `recvmmsg/sendmmsg` 批量收发 UDP（已完成：MIPS 汇编 ChaCha20、融合 XOR、Poly1305 MADD、对齐快路径、per-packet deadline 削减、环形重放窗口、进程/内核丢包与 CPU 分项指标、Web 轮询 TTL 缓存、VPS 侧 x/crypto；下一步先看指标里 UDP 系统调用与丢包占比再决定是否批量收发） |
| 传输 | 仅 UDP；若 ISP 对 UDP 限速/丢包，换端口（443/53）或走 IPv6 通常改善 |
| 双栈 | 隧道内只承载 IPv4（LAN 也只发 IPv4，方案 A）；VPS 出口访问 v4/v6 目标均可 |
| 多客户端 | 当前服务端单会话（一个路由器）；多台设备请每台一对 KEY/端口 |
| 平台 | 仅 Linux（路由器和 VPS）；Windows 下仅可 `genkey` 与跑单测 |
| 内核缓冲 | 路由器 `/etc/sysctl.conf` 与 VPS `/etc/sysctl.d/90-mtun.conf` 已把 `rmem_max`/`wmem_max` 放大（1 MB / 4 MB），否则 `mtun` 设置的 1 MB / 4 MB socket 缓冲会被内核截断并出现 `Udp6RcvbufErrors` |
| 防火墙共存 | 路由器上不要开 software flow offloading（会绕过策略路由/MSS） |
| 安全 | 静态 PSK、无前向保密；握手不校验时间戳（故意，避免路由器时钟未同步时死锁）；v2 提供握手防重放、去固定指纹与随机 keepalive，但未做协议伪装/全流量填充 |

## 目录结构

```
mtun/
├── main.go                 CLI / 角色分发
├── crypto.go               握手、密钥派生（newAEAD 按平台选择实现）
├── crypto_soft.go          mips/mipsle：internal/soft（手写汇编）
├── crypto_std.go           非 MIPS：x/crypto/chacha20poly1305（线格式一致）
├── session.go              会话状态、环形抗重放窗口
├── tunnel.go               txLoop / clientRx / serverRx
├── metrics.go              进程内计数器与 /tmp/mtun.stats 快照
├── platform_linux.go       TUN 创建与 ioctl 配置、SO_MARK、UDP dial
├── platform_other.go       非 Linux 桩（仅用于本机 go test / genkey）
├── web.go                  Web 控制台后端：登录/会话、配置、状态、探测、网络/客户端/日志/系统接口
├── webcache.go             控制台命令输出的 TTL 缓存（配置 5 分钟 / 动态 15 秒）
├── web_rates.go            吞吐历史每秒采样（TUN sysfs 计数器，15 分钟环形缓冲）与 /api/rates
├── wifi.go                 Web 控制台无线接口：读取 UCI 频段/SSID/密码、保存并 wifi reload
├── httpsrv.go              极简 HTTP/1.1 服务端（替代 net/http，省 1 MB+）
├── jsonmini.go             极简 JSON 编解码（替代 encoding/json）
├── dnsmini.go              极简 HTTP GET 探测与 DNS A/AAAA 存根解析
├── sysinfo_linux.go        statfs / /proc 进程查找（Linux 实现）
├── sysinfo_other.go        非 Linux 桩
├── webui/                  内嵌前端构建产物（index.html / app.css / theme.js / app.js / favicon.svg）
├── webui-src/              前端源码（Preact + Tailwind）：src/、tools/package.py、tests/、NOTICE.txt
├── docs/screenshots/       README 界面截图（示例数据）
├── mtun_test.go            协议与窗口单测
├── web_test.go             控制台接口端到端单测（假系统注入）
├── webcache_test.go        缓存 TTL/失效与统计快照解析单测
├── mini_test.go            mini HTTP/JSON/DNS 协议单测
├── internal/soft/          32 位友好的纯 Go ChaCha20-Poly1305（RFC 8439）
├── cmd/cryptobench/        算法吞吐对照基准（非固件组成部分）
├── dist/                   已编译产物（mipsle / amd64 / arm64）
├── .github/workflows/      GitHub Actions：测试、交叉编译、固件构建、tag 发布 Release
└── deploy/
    ├── build-firmware.sh   ImageBuilder 一键把 mtun 打进 HC5761 固件（Linux x86_64）
    ├── openwrt/files/...   /usr/bin/mtun 源码外：init.d（mtun、mtunweb、mtunwifi、mtunmac）、mtun.conf、netup、hotplug、uci-defaults、etc/config/*、shadow
    └── vps/                install.sh（VPS 一键安装/升级）、mtun.service、mtun-vps-netup.sh、server.env.example
```
