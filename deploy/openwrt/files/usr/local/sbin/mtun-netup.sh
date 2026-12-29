#!/bin/sh
# mtun-netup.sh - OpenWrt routing / firewall glue for mtun0. Idempotent.
#
# Policy routing layout:
#   table 100 ("underlay"): copy of the real WAN default route, used by fwmark MARK
#                           (the tunnel's own UDP socket)
#   table 200 ("tunnel")  : default dev tun + LAN prefix + unreachable guard
#   rule prio 50  fwmark MARK lookup 100
#   rule prio 100 from all       lookup 200
# If the tun route vanishes it falls through to the unreachable guard and the
# packet is dropped, so traffic can never leak to WAN while mtun restarts.

. /etc/mtun.conf 2>/dev/null

TUN=${TUN:-mtun0}
MARK=${MARK:-0x66}
LAN=${LAN:-br-lan}
MTU=${MTU:-1360}

if [ "$1" = "--watch" ]; then
	while true; do
		# re-apply if the tun route OR the underlay (table 100) disappears;
		# 10s is plenty for a route that only vanishes on link loss / restart
		if ! ip -4 route show table 200 default 2>/dev/null | grep -q "dev $TUN" || \
		   ! ip -4 route show table 100 default 2>/dev/null | grep -q .; then
			"$0" once >/dev/null 2>&1
		fi
		sleep 10
	done
fi

# wait for the tun device to appear (max 10s)
i=0
while ! ip link show dev "$TUN" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -gt 100 ] && exit 1
	sleep 0.1
done

ip link set dev "$TUN" mtu "$MTU" up

# ---- underlay table 100: copy the real main-table default route -------------
DEF=$(ip -4 route show table main default 2>/dev/null | head -n 1)
if [ -n "$DEF" ]; then
	ip route replace $DEF table 100 2>/dev/null
fi

# ---- tunnel table 200 -------------------------------------------------------
LAN_NET=$(ip -4 route show dev "$LAN" scope link 2>/dev/null | awk 'NR==1{print $1}')
# keep the WAN link's own subnet on the local wire (upstream router UI / DNS),
# but no default route there: everything else must go through the tunnel
WANDEV=$(echo "$DEF" | awk '{for(i=1;i<=NF;i++) if($i=="dev"){print $(i+1); exit}}')
if [ -n "$WANDEV" ]; then
	WAN_NET=$(ip -4 route show table main dev "$WANDEV" scope link 2>/dev/null | awk 'NR==1{print $1}')
	[ -n "$WAN_NET" ] && ip route replace "$WAN_NET" dev "$WANDEV" table 200 2>/dev/null
fi
ip route replace 10.8.0.0/24 dev "$TUN" table 200 2>/dev/null
[ -n "$LAN_NET" ] && ip route replace "$LAN_NET" dev "$LAN" table 200 2>/dev/null
ip route replace default dev "$TUN" metric 10 table 200
ip route replace unreachable default metric 1000 table 200 2>/dev/null

# ---- rules ------------------------------------------------------------------
ip rule show | grep -q "fwmark $MARK lookup 100" || ip rule add priority 50 fwmark "$MARK" lookup 100
ip rule show | grep -q "lookup 200" || ip rule add priority 100 lookup 200

# ---- MSS clamp for forwarded SYNs entering the tunnel -----------------------
MSS=$((MTU - 40))
nft add table ip mtun 2>/dev/null
nft 'add chain ip mtun mss { type filter hook forward priority -150; policy accept; }' 2>/dev/null
nft flush chain ip mtun mss 2>/dev/null
nft add rule ip mtun mss oifname "$TUN" tcp flags syn tcp option maxseg size set "$MSS" 2>/dev/null

# ---- make fw4 accept LAN->tun and masquerade it: add tun to the wan zone ----
if ! uci -q show firewall | grep -q "device='$TUN'"; then
	idx=$(uci -q show firewall | sed -n "s/^firewall\.@zone\[\([0-9]*\)\]\.name='wan'\$/\1/p" | head -n 1)
	if [ -n "$idx" ]; then
		uci add_list "firewall.@zone[$idx].device=$TUN"
		uci commit firewall
		fw4 reload 2>/dev/null
	fi
fi
