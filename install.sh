#!/bin/sh
# SuperWiFi installer for OpenWrt.
#
#   wget -qO- https://raw.githubusercontent.com/Samiul286/SupurWiFi/main/install.sh | sh
#
# Options (environment variables, all optional):
#   SW_VERSION=v2026.12.19   install a given release instead of the latest
#   SW_NAME="My WiFi"        network name (asked interactively when missing)
#   SW_ADMIN_MAC=aa:bb:...   device allowed to reach the router's management ports
#   SW_ADMIN_USER / SW_ADMIN_PASS   first dashboard owner (asked interactively when missing)
#   SW_MAX_SESSIONS=100      how many devices may be online at once
# Uninstall:   ... | sh -s -- --uninstall          (keeps your data in /etc/bago)
#              ... | sh -s -- --uninstall --purge  (also deletes the data)
set -eu
# Everything runs inside main() so a piped script is read completely before it starts.
main() {

REPO=${SW_REPO:-Samiul286/SupurWiFi}
VERSION=${SW_VERSION:-latest}
if [ -n "${SW_BASE_URL:-}" ]; then BASE=$SW_BASE_URL
elif [ "$VERSION" = latest ]; then BASE="https://github.com/$REPO/releases/latest/download"
else BASE="https://github.com/$REPO/releases/download/$VERSION"; fi

ADMIN_IP=10.10.10.10
ADMIN_HOST=admin.superwifi.lan
CONF=/etc/bago/node.json
SOCK=/var/run/bago/control.sock
INIT=/etc/init.d/superwifi
MARK="# superwifi-hotspot"

say()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }
tty_ok() { [ -r /dev/tty ] && [ -w /dev/tty ] && (exec </dev/tty) 2>/dev/null; }
ask() { # ask VAR "question" [secret]
	tty_ok || return 1
	printf '%s ' "$2" >/dev/tty
	[ "${3:-}" = secret ] && stty -echo </dev/tty 2>/dev/null || true
	IFS= read -r _a </dev/tty || _a=
	[ "${3:-}" = secret ] && { stty echo </dev/tty 2>/dev/null || true; printf '\n' >/dev/tty; }
	eval "$1=\$_a"
}

[ "$(id -u)" = 0 ] || die "run this as root on the router"
[ -f /etc/openwrt_release ] || die "this installer is for OpenWrt routers"

LANDEV=$(uci -q get network.lan.device || echo br-lan)

uninstall() {
	say "Removing SuperWiFi"
	[ -x $INIT ] && { $INIT stop || true; $INIT disable || true; }
	rm -f $INIT /usr/sbin/superwifid /usr/sbin/sw /etc/hotplug.d/ntp/20-superwifi /etc/hotplug.d/iface/99-superwifi /tmp/.bago-nft.rules
	rm -rf /usr/share/bago /var/run/bago
	nft delete table inet superwifi 2>/dev/null || true
	nft delete table inet superwifi_dns 2>/dev/null || true
	tc qdisc del dev "$LANDEV" root 2>/dev/null || true
	tc qdisc del dev "$LANDEV" ingress 2>/dev/null || true
	ip link del "ifb4$LANDEV" 2>/dev/null || true
	if uci -q get network.swadmin >/dev/null; then uci delete network.swadmin; uci commit network; /etc/init.d/network reload; fi
	if [ -f /etc/bago/uhttpd.https.orig ]; then
		uci -q delete uhttpd.main.listen_https || true
		for a in $(cat /etc/bago/uhttpd.https.orig); do uci add_list uhttpd.main.listen_https="$a"; done
		uci commit uhttpd; /etc/init.d/uhttpd restart >/dev/null 2>&1 || true
		rm -f /etc/bago/uhttpd.https.orig
	fi
	DNS_CHANGED=0
	for f in /etc/dnsmasq.d/superwifi-captive.conf /etc/dnsmasq.d/superwifi-family.conf; do
		if [ -f "$f" ]; then rm -f "$f"; DNS_CHANGED=1; fi
	done
	if uci -q get dhcp.swadmin >/dev/null; then uci delete dhcp.swadmin; uci commit dhcp; DNS_CHANGED=1; fi
	if [ "$DNS_CHANGED" = 1 ]; then /etc/init.d/dnsmasq restart >/dev/null 2>&1 || /etc/init.d/dnsmasq reload >/dev/null 2>&1 || true; fi
	if [ "${1:-}" = --purge ]; then rm -rf /etc/bago; say "Data deleted."; else say "Your data is kept in /etc/bago (use --purge to delete it)."; fi
	say "Done."
}
case "${1:-}" in --uninstall) shift; uninstall "${1:-}"; exit 0;; esac

# Another SuperWiFi edition owns the same service name: never overwrite it.
if [ -f $INIT ] && ! grep -q "$MARK" $INIT; then
	die "$INIT belongs to another SuperWiFi edition. Remove it first."
fi

case "$(uname -m)" in
	armv7*) ARCH=armv7 ;;
	aarch64|arm64) ARCH=arm64 ;;
	x86_64|amd64) ARCH=x86_64 ;;
	mips*) die "MIPS routers are not supported yet (ARMv7, ARM64 and x86_64 are)." ;;
	*) die "unsupported CPU: $(uname -m)" ;;
esac
MEM=$(awk '/MemTotal/ {print int($2/1024)}' /proc/meminfo)
[ "$MEM" -ge 100 ] || warn "only ${MEM} MiB RAM: 128 MiB or more is recommended"

PKGS="tc-full ip-full conntrack kmod-ifb kmod-sched-core kmod-sched"
say "Installing system packages: $PKGS"
if command -v apk >/dev/null 2>&1; then apk update >/dev/null && apk add $PKGS >/dev/null
elif command -v opkg >/dev/null 2>&1; then opkg update >/dev/null && opkg install $PKGS >/dev/null
else die "no package manager (apk/opkg) found"; fi

fetch() {
	if command -v curl >/dev/null 2>&1; then curl -fsSL -o "$2" "$1"
	else wget -q -O "$2" "$1"; fi
}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
FILE=superwifi-linux-$ARCH.tar.gz
say "Downloading $FILE ($VERSION)"
fetch "$BASE/$FILE" "$TMP/$FILE" || die "download failed: $BASE/$FILE"
fetch "$BASE/SHA256SUMS" "$TMP/SHA256SUMS" || die "download failed: SHA256SUMS"
(cd "$TMP" && grep " $FILE\$" SHA256SUMS | sha256sum -c - >/dev/null) || die "checksum mismatch: download corrupted"
tar -xzf "$TMP/$FILE" -C "$TMP"
PKG=$TMP/superwifi

FRESH=1; [ -f /etc/bago/.installed ] && FRESH=0
[ -x $INIT ] && { $INIT stop 2>/dev/null || true; }

say "Installing files"
install -m 0755 "$PKG/bin/superwifid" /usr/sbin/superwifid 2>/dev/null || cp "$PKG/bin/superwifid" /usr/sbin/superwifid
chmod 0755 /usr/sbin/superwifid
if [ -L "$PKG/bin/sw" ] || cmp -s "$PKG/bin/superwifid" "$PKG/bin/sw"; then
	ln -sf superwifid /usr/sbin/sw
else
	install -m 0755 "$PKG/bin/sw" /usr/sbin/sw 2>/dev/null || cp "$PKG/bin/sw" /usr/sbin/sw
	chmod 0755 /usr/sbin/sw
fi
rm -rf /usr/share/bago/portal && mkdir -p /usr/share/bago && cp -R "$PKG/portal" /usr/share/bago/portal
cp "$PKG/files/superwifi.init" $INIT && chmod 0755 $INIT
mkdir -p /etc/hotplug.d/ntp && cp "$PKG/files/ntp-hotplug" /etc/hotplug.d/ntp/20-superwifi
mkdir -p /etc/bago && chmod 0700 /etc/bago

if [ ! -f $CONF ]; then
	say "Writing $CONF"
	LANJSON=$(ubus call network.interface.lan status)
	LANIP=$(printf '%s' "$LANJSON" | jsonfilter -e '@["ipv4-address"][0].address')
	LANMASK=$(printf '%s' "$LANJSON" | jsonfilter -e '@["ipv4-address"][0].mask')
	[ -n "${LANIP:-}" ] || die "could not read the LAN address"
	MAC=${SW_ADMIN_MAC:-}
	if [ -z "$MAC" ] && [ -n "${SSH_CLIENT:-}" ]; then
		MAC=$(ip neigh show "${SSH_CLIENT%% *}" 2>/dev/null | awk '/lladdr/ {print $5; exit}')
	fi
	if [ -z "$MAC" ]; then
		die "could not detect your device's MAC address. Re-run with SW_ADMIN_MAC=aa:bb:cc:dd:ee:ff (the device you manage the router from)."
	fi
	umask 077
	cat > $CONF <<EOF
{
  "platform": "openwrt",
  "data_dir": "/etc/bago/data",
  "portal_dir": "/usr/share/bago/portal",
  "listen": ":8080",
  "control_socket": "$SOCK",
  "ntp_marker": "/var/run/bago/ntp-synced",
  "admin_listen": "$ADMIN_IP:443",
  "admin_hosts": ["$ADMIN_IP", "10.0.0.2", "$ADMIN_HOST"],
  "network": {
    "lan_interface": "$LANDEV",
    "lan_subnet": "$LANIP/$LANMASK",
    "manage_root_qdisc": true,
    "gate_ttl_seconds": 20,
    "portal_port": 8080,
    "max_sessions": ${SW_MAX_SESSIONS:-100},
    "admin_macs": ["$MAC"]
  }
}
EOF
	say "Management access locked to $MAC (this device)"
fi

# The router's own web interface (LuCI) listens on every address on port 443; keep it on the LAN
# address only so the dashboard can use 10.10.10.10:443. The original setting is saved for --uninstall.
if uci -q get uhttpd.main >/dev/null && [ ! -f /etc/bago/uhttpd.https.orig ]; then
	LANIP_NOW=$(ubus call network.interface.lan status | jsonfilter -e '@["ipv4-address"][0].address')
	uci -q get uhttpd.main.listen_https > /etc/bago/uhttpd.https.orig || true
	uci -q delete uhttpd.main.listen_https || true
	uci add_list uhttpd.main.listen_https="$LANIP_NOW:443"
	uci commit uhttpd
	/etc/init.d/uhttpd restart >/dev/null 2>&1 || true
	say "Router web interface (LuCI) kept on https://$LANIP_NOW"
fi

if ! uci -q get network.swadmin >/dev/null; then
	say "Adding the dashboard address $ADMIN_IP ($ADMIN_HOST)"
	uci set network.swadmin=interface
	uci set network.swadmin.proto=static
	uci set network.swadmin.device="$LANDEV"
	uci set network.swadmin.ipaddr=$ADMIN_IP
	uci set network.swadmin.netmask=255.255.255.255
	uci commit network
	uci set dhcp.swadmin=domain
	uci set dhcp.swadmin.name=$ADMIN_HOST
	uci set dhcp.swadmin.ip=$ADMIN_IP
	uci commit dhcp
	/etc/init.d/network reload; /etc/init.d/dnsmasq reload
	sleep 3
fi

/etc/init.d/sysntpd restart >/dev/null 2>&1 || true
$INIT enable
$INIT start
i=0; while [ ! -S $SOCK ] && [ $i -lt 30 ]; do sleep 1; i=$((i+1)); done
[ -S $SOCK ] || die "the service did not start: run 'logread -e superwifid' to see why"

STATUS=$(sw --json status 2>/dev/null || true)
ENTITY=$(printf '%s' "$STATUS" | jsonfilter -e '@.engine.entity' 2>/dev/null || true)
if [ -z "$ENTITY" ]; then
	NAME=${SW_NAME:-}
	[ -n "$NAME" ] || ask NAME "Network name (shown to your customers):" || true
	[ -n "$NAME" ] || NAME="SuperWiFi"
	sw init "$NAME" >/dev/null && say "Network \"$NAME\" created"
fi

U=${SW_ADMIN_USER:-}; P=${SW_ADMIN_PASS:-}
if [ $FRESH = 1 ] || [ -n "$U" ]; then
	[ -n "$U" ] || ask U "Dashboard username:" || true
	if [ -n "$U" ] && [ -z "$P" ]; then ask P "Dashboard password (8+ characters):" secret || true; fi
	if [ -n "$U" ] && [ -n "$P" ]; then
		printf '%s\n' "$P" | sw admin-add "$U" owner >/dev/null 2>&1 && say "Owner \"$U\" created" || warn "could not create the owner: run 'sw admin-add <username> owner'"
	else
		warn "no dashboard owner yet: run 'sw admin-add <username> owner'"
	fi
fi

touch /etc/bago/.installed
VER=$(/usr/sbin/superwifid -version 2>/dev/null || echo "?")
cat <<EOF

  SuperWiFi $VER is running.

  Dashboard   https://$ADMIN_IP   (or https://$ADMIN_HOST)
              Accept the router's own certificate once in your browser.
  Portal      customers are sent to the sign-in page automatically.
  Status      sw status

EOF
}
main "$@"
