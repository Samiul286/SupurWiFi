# SuperWiFi — full rebuild (from the PRD of release v2026.12.20.17)

A complete, buildable re-implementation of the SuperWiFi router product from
`SuperWiFi_PRD.md` (the "Full Rebuild Specification" of release
`v2026.12.20.17`): a single Go binary (`superwifid` / CLI `sw`) that turns an
OpenWrt router into a self-contained prepaid-WiFi business — captive portal,
prepaid cards, subscribers, live sessions, accounting, statistics, finance,
card designer + A4 printing, family DNS filtering, team admins, and a
mobile-first English/Bangla dashboard (PWA).

## Install in one line

SSH into your OpenWrt router **from the device you will manage it with** (phone or laptop on the LAN), then run:

```sh
wget -qO- https://raw.githubusercontent.com/Samiul286/SupurWiFi/main/install.sh | sh
```

The installer picks the right build for your router, verifies its checksum, installs the few system packages it needs, asks for your network name and a dashboard owner, and starts the service. When it finishes, open `https://10.0.0.2` from the same device.

> [!IMPORTANT]
> SuperWiFi turns your LAN into a hotspot: every device on it must sign in with a card or a subscriber account before it can browse. Management (SSH, LuCI, the dashboard) stays open only to the device you installed from.

| | |
|---|---|
| **Routers** | OpenWrt 25.12 (tested), ARMv7, ARM64 or x86_64, 128 MB RAM or more |
| **Builds** | `superwifi-linux-armv7`, `superwifi-linux-arm64`, `superwifi-linux-x86_64` on the [Releases](https://github.com/Samiul286/SupurWiFi/releases) page |
| **Not yet** | 32-bit MIPS routers |

## What's inside

| Path | Contents |
|---|---|
| `main.go` | `argv[0]` dispatch: `superwifid` = daemon, `sw` = CLI |
| `internal/config` | `node.json` schema, validation, atomic saves |
| `internal/store` | SQLite (WAL): core.db v10 + runtime.db v4, byte-identical schema to the shipped release |
| `internal/vcode` | voucher-code crypto: normalization (Arabic digits), HMAC-SHA256 digests, AES-256-GCM ciphers |
| `internal/engine` | sign-in pipeline (§7), sessions, schedules, 10 s accounting tick, 60 s flash-friendly flush, 20 s gate keep-alive, per-IP rate limiter |
| `internal/kernel` | platform layer: `mock/v1` lab profile + OpenWrt (nftables tables + HTB/IFB shaping, §6) |
| `internal/portal` | customer captive portal HTTP API + static files + OS probe redirects |
| `internal/admin` | dashboard API (`/admin/api/v1/*`), auth (bcrypt, rolling CSRF, roles), statistics & finance engine |
| `internal/control`, `internal/cli` | the `sw` control-socket protocol and CLI |
| `internal/tlsca` | per-router CA + leaf certificate (ECDSA P-256) |
| `assets/ui` | the dashboard SPA (embedded via `go:embed`) — the original's own `ui/*` assets, harvested verbatim |
| `portal/` | the shipped customer portal files (identical to the release payload) |
| `files/` | procd init script, NTP + LAN hotplug scripts (shipped payload) |
| `install.sh` | the one-line installer (shipped payload) |
| `scripts/build.sh` | builds the 3-arch release (tarballs + SHA256SUMS) |
| `scripts/e2e.sh` + `probes/` | differential end-to-end verification vs. the reference binary |
| `dist/` | built release artifacts (run `scripts/build.sh` to regenerate) |

## Build

Requires Go ≥ 1.24 (built and verified with Go 1.27.5).

```sh
scripts/build.sh          # → dist/superwifi-linux-{x86_64,arm64,armv7}.tar.gz + SHA256SUMS
```

Single binary:

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o superwifid .
```

## Run (mock lab profile — no router needed)

```sh
mkdir -p /tmp/lab/data && chmod 700 /tmp/lab /tmp/lab/data && touch /tmp/lab/ntp-synced
cat > /tmp/lab/node.json <<'EOF'
{
  "platform": "mock",
  "data_dir": "/tmp/lab/data",
  "portal_dir": "./portal",
  "listen": ":8080",
  "control_socket": "/tmp/lab/control.sock",
  "ntp_marker": "/tmp/lab/ntp-synced",
  "admin_listen": "127.0.0.1:8443",
  "admin_hosts": ["127.0.0.1", "localhost"],
  "admin_tls": false,
  "network": {"lan_interface": "br-lan", "lan_subnet": "192.168.1.1/24",
              "manage_root_qdisc": false, "gate_ttl_seconds": 20,
              "portal_port": 8080, "max_sessions": 100, "admin_macs": []}
}
EOF
./superwifid -config /tmp/lab/node.json
# second shell:
ln -s superwifid sw
./sw --socket /tmp/lab/control.sock init "Sunrise WiFi"
printf 'YourPassword99\n' | ./sw --socket /tmp/lab/control.sock admins set admin owner
# dashboard: http://127.0.0.1:8443   (mock = plain HTTP, no TLS)
# portal:    http://127.0.0.1:8080/portal/
```

On a real router, install via the shipped `install.sh` (see the PRD §3.2);
the daemon then runs as a procd service with TLS on `https://10.0.0.2`.

## Verify (differential test against the reference binary)

`scripts/e2e.sh` runs the *original* release binary and this rebuild side by
side in mock mode, drives the identical 113-step API/CLI probe through both,
and diffs the captures — status codes, response shapes, **field names and
field order**, security headers and CLI output (volatile values masked).

Current result: **all 113 HTTP steps + 12 CLI commands match**, with 2
residual entries that are one-time anomalies of the reference baseline
capture itself (documented in `REBUILD_NOTES.md`).

## Layout notes

* The dashboard SPA (`assets/ui`) and the portal payload (`portal/`) are the
  shipped product files, used verbatim so the UI is pixel-identical; the
  rebuild is the Go binary that serves and drives them.
* SQLite is linked via the pure-Go driver (`modernc.org/sqlite`) so the same
  source cross-compiles to all three supported router architectures without
  a C toolchain. The database contract (schema v10/v4, WAL, dirty-flag
  pipeline, `wal_checkpoint(TRUNCATE)` on clean stop) is identical.
