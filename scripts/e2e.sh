#!/bin/bash
# End-to-end behavioral verification against the shipped reference binary.
#
#  1. Runs the reference binary (from the release tarball) in mock mode and
#     records a baseline (lab-reset + probes/probe.py).
#  2. Runs the freshly built binary through the identical probe.
#  3. Diffs the two captures (probes/diff_baseline.py): status codes,
#     response shapes, field names AND field order, headers and CLI output.
#
# Requirements: python3, the original superwifi-linux-x86_64.tar.gz asset.
set -euo pipefail
cd "$(dirname "$0")/.."
WORK=${WORK:-/tmp/sw-e2e}

# reference (original) lab
mkdir -p "$WORK/lab/data" "$WORK/ref-bin" "$WORK/reb-bin"
if [ ! -x "$WORK/ref-bin/superwifid" ]; then
  tar -xzf "$(dirname "$0")/../../superwifi-linux-x86_64.tar.gz" -C "$WORK"
  cp "$WORK/superwifi/bin/superwifid" "$WORK/ref-bin/"
fi
cp -r "$WORK/superwifi/portal" "$WORK/ref-portal"

echo "==> building rebuild"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$WORK/reb-bin/superwifid" .
ln -sf "$WORK/reb-bin/superwifid" "$WORK/reb-bin/sw"

run_lab () { # $1=bindir $2=labdir $3=outdir
  local bin="$1" lab="$2" out="$3"
  pkill -f "$bin/superwifid" 2>/dev/null || true
  sleep 1
  rm -rf "$lab/data" "$lab/control.sock"
  mkdir -p "$lab/data"; chmod 700 "$lab" "$lab/data"
  : > "$lab/ntp-synced"
  cat > "$lab/node.json" <<EOF
{
  "platform": "mock",
  "data_dir": "$lab/data",
  "portal_dir": "$( [ -d "$lab/portal" ] || cp -r "$WORK/ref-portal" "$lab/portal"; echo "$lab/portal")",
  "listen": ":8080",
  "control_socket": "$lab/control.sock",
  "ntp_marker": "$lab/ntp-synced",
  "admin_listen": "127.0.0.1:8443",
  "admin_hosts": ["127.0.0.1", "127.0.0.1:8443", "localhost", "admin.superwifi.lan"],
  "admin_tls": false,
  "network": {"lan_interface": "br-lan", "lan_subnet": "192.168.1.1/24",
    "manage_root_qdisc": false, "gate_ttl_seconds": 20, "portal_port": 8080,
    "max_sessions": 100, "admin_macs": []}
}
EOF
  ln -sf "$bin/superwifid" "$lab/sw"
  (cd "$lab" && nohup "$bin/superwifid" -config node.json > daemon.log 2>&1 &)
  for i in $(seq 1 30); do [ -S "$lab/control.sock" ] && break; sleep 0.5; done
  "$bin/sw" --socket "$lab/control.sock" init "Sunrise WiFi"
  printf 'LabPass99\n' | "$bin/sw" --socket "$lab/control.sock" admins set admin owner
  BAGO_LAB="$lab" BAGO_OUT="$out" BAGO_SOCK="$lab/control.sock" \
    python3 probes/probe.py > "$out.log" 2>&1
}

run_lab "$WORK/ref-bin" "$WORK/lab-ref" "$WORK/probe-original"
run_lab "$WORK/reb-bin" "$WORK/lab-reb" "$WORK/probe-rebuild"
python3 probes/diff_baseline.py "$WORK/probe-original/baseline.json" "$WORK/probe-rebuild/baseline.json"
