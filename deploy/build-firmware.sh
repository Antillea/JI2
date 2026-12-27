#!/bin/sh
# build-firmware.sh — bake mtun into a minimal OpenWrt image for HiWiFi HC5761
# (极路由2, MT7620A / 16MB flash / 128MB RAM) using OpenWrt ImageBuilder.
#
# Run on Linux x86_64 (WSL2 / container / VM). Needs: curl, tar, zstd, make.
#
# Usage:
#   sh deploy/build-firmware.sh               # Wi-Fi on; no LuCI, no USB/SD, no PPPoE
#   KEEP_WIFI=0 sh deploy/build-firmware.sh   # absolute minimal: no Wi-Fi either
#   EXTRA_PACKAGES="tcpdump" sh deploy/build-firmware.sh
#
# Output: dist/firmware-$REL/*-sysupgrade.bin  (flash via Breed web UI,
#         keep Bootloader + EEPROM checked, firmware area only)
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
REL=${REL:-25.12.7}
TARGET=ramips/mt7620
PROFILE=hiwifi_hc5761
WORK=${WORK:-$ROOT/.ib}
# the tarball extracts to openwrt-imagebuilder-$REL-$(echo $TARGET | tr / -).Linux-x86_64
IB_DIR="$WORK/openwrt-imagebuilder-$REL-$(echo "$TARGET" | tr / -).Linux-x86_64"
STAGE="$WORK/files"
OUT="$ROOT/dist/firmware-$REL"
EXTRA_PACKAGES=${EXTRA_PACKAGES:-}
KEEP_WIFI=${KEEP_WIFI:-1}

[ -f "$ROOT/dist/mtun-linux-mipsle" ] || {
	echo "missing $ROOT/dist/mtun-linux-mipsle; build it first (see README)" >&2
	exit 1
}

# Always dropped: Web UI stack, RA/DHCPv6 server (LAN is IPv4-only), PPPoE, nft flowtable
STRIP="-luci -luci-base -luci-theme-bootstrap -uhttpd -uhttpd-mod-ubus -rpcd -rpcd-mod-rpcsys \
-odhcpd-ipv6only -ppp -ppp-mod-pppoe -kmod-nft-offload"
# Always dropped: USB + SD card (unused hardware)
USB_STRIP="-kmod-usb-core -kmod-usb2 -kmod-usb-ohci -kmod-mmc-mtk -kmod-usb-ledtrig-usbport"
# Dropped unless KEEP_WIFI=1: Wi-Fi drivers/daemons (2.4G rt2800soc + 5G MT7610E mt76x0e)
WIFI_STRIP="-wpad-basic-mbedtls -wpad-openssl -hostapd-common -kmod-rt2800-soc -kmod-rt2x00-soc \
-kmod-mac80211 -kmod-mt76x0e -kmod-mt76-core -kmod-mt76 -kmod-mt76x2 -kmod-mt7603"

STRIP="$STRIP $USB_STRIP"
if [ "$KEEP_WIFI" != "1" ]; then
	STRIP="$STRIP $WIFI_STRIP"
fi

# ---- 1. stage overlay (this ends up in the rootfs, / is the target root) ----
rm -rf "$STAGE"
mkdir -p "$STAGE/usr/bin"
cp -a "$ROOT/deploy/openwrt/files/." "$STAGE/"
install -m 0755 "$ROOT/dist/mtun-linux-mipsle" "$STAGE/usr/bin/mtun"
chmod 0755 "$STAGE/etc/init.d/mtun" \
	"$STAGE/etc/init.d/mtunweb" \
	"$STAGE/etc/init.d/mtunwifi" \
	"$STAGE/etc/init.d/mtunmac" \
	"$STAGE/usr/local/sbin/mtun-netup.sh" \
	"$STAGE/etc/hotplug.d/iface/90-mtun" \
	"$STAGE/etc/uci-defaults/99-mtun"
chmod 0600 "$STAGE/etc/mtun.conf" "$STAGE/etc/shadow"

# Pre-seed rc.d start links in the squashfs: flashing with Breed keeps the old
# overlay, where the whiteout of the consumed /etc/uci-defaults/99-mtun hides
# the new first-boot script, so services must not depend on "enable" from it.
mkdir -p "$STAGE/etc/rc.d"
ln -sf ../init.d/mtunmac "$STAGE/etc/rc.d/S15mtunmac"
ln -sf ../init.d/mtunwifi "$STAGE/etc/rc.d/S90mtunwifi"
ln -sf ../init.d/mtunweb "$STAGE/etc/rc.d/S96mtunweb"
ln -sf ../init.d/mtun "$STAGE/etc/rc.d/S99mtun"

# ---- 2. fetch ImageBuilder (once) -------------------------------------------
if [ ! -d "$IB_DIR" ]; then
	mkdir -p "$WORK"
	url="https://downloads.openwrt.org/releases/$REL/targets/$TARGET/openwrt-imagebuilder-$REL-$(echo "$TARGET" | tr / -).Linux-x86_64.tar.zst"
	echo "downloading $url"
	curl -fL --retry 3 "$url" -o "$WORK/ib.tar.zst"
	tar --use-compress-program=unzstd -xf "$WORK/ib.tar.zst" -C "$WORK"
fi

cd "$IB_DIR"

# show the real default package list for this profile before building
make info PROFILE="$PROFILE" | sed -n '/Packages:/,/SupportedDevices:/p'

# ---- 3. build ----------------------------------------------------------------
# shellcheck disable=SC2086
make image \
	PROFILE="$PROFILE" \
	PACKAGES="kmod-tun ip-full $STRIP $EXTRA_PACKAGES" \
	FILES="$STAGE" \
	BIN_DIR="$OUT"

echo
echo "=== firmware in $OUT ==="
ls -lh "$OUT"
echo
echo "After flashing, log in on 192.168.77.1 as root / admin (change it with: passwd):"
echo "  mtun genkey                     # on VPS; put same KEY + SERVER on router"
echo "  vi /etc/mtun.conf"
echo "  /etc/init.d/mtun restart"
echo "  logread -f | grep mtun"
