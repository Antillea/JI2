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
