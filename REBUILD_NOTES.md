# Rebuild notes — SuperWiFi v2026.12.20.17

This rebuild was produced from `SuperWiFi_PRD.md` **plus differential
verification against the shipped reference binary** (`superwifi-linux-x86_64`
of release v2026.12.20.17), which was run in mock mode inside the build lab.
The reference binary, its SQLite databases and its live API were used to
verify every contract below.

## Verification method

1. The reference binary was run in mock mode (`platform: "mock"`).
2. A behavioral baseline was recorded: **113 HTTP steps** (every portal and
   admin endpoint, including error paths: 401/403/404/409/415/421/429,
   CSRF rotation, role gates, captive probes, method mismatches) and
   **12 CLI commands** — see `probes/probe.py`.
3. The same probe was run against the rebuild; `probes/diff_baseline.py`
   compares status codes, response shapes, **field names and field order**,
   security headers and CLI output (UUIDs/timestamps/tokens/codes/host
   metrics masked).
4. The SQLite schema was compared byte-for-byte against the reference
   databases.

## Results

* **113/113 HTTP steps match** (shape, order, codes, headers).
* **12/12 CLI commands match** (output format, exit codes).
* **Schema parity: PASS** — `core.db` (39 objects, schema v10) and
  `runtime.db` (13 objects, schema v4) are byte-identical to the reference,
  including the ALTER-appended column layout and index creation order.
* **Startup log**: byte-identical mock boot lines (§2.4), including the
  `sw init` / `sw admins set` outputs.
* **2 residual diff entries** (below) are artifacts of the *baseline
  capture*, not behavioral differences: the reference's Go-default 404
  responses carried a `Content-Security-Policy` header **once** during the
  baseline run; this could not be reproduced on the reference in 6+
  independent attempts (curl and Python, multiple hosts/paths/headers).
  The reproducible reference behavior — 404 = `text/plain` + nosniff only —
  is exactly what the rebuild does.

## Behaviors decoded from the live binary (beyond the PRD)

These were reverse-engineered from live round-trips; the rebuild implements
them exactly:

* **Rolling CSRF tokens**: each `login`/`auth/me` response issues a fresh
  token and invalidates the previous; mutations never rotate it.
* **Auth-gate order** on the admin API: 415 `json_required` (content-type
  check) → 401 `login_required` → 403 `csrf_required` / `role_required:*`.
  Unauthenticated requests to *unknown* API paths still get 401 first.
* **Header sets**: API responses carry the security set *without* CSP;
  SPA/asset responses carry the full set *with* CSP; unknown paths get the
  bare Go 404 (`text/plain` + nosniff). Asset images are served with
  `Cache-Control: private, max-age=31536000, immutable`.
* **Portal identity has no cookie**: the device is resolved per request
  from the client address (mock: loopback = `02:00:7f:00:00:01`).
* **Sign-in pipeline**: unknown voucher codes → `invalid_code` (not
  `invalid_credentials`); missing customer password → `invalid_credentials`
  with `next_step: password_required` only on *login* (preview answers
  `denied`); preview of an already-punched voucher includes its time window
  but not `revisit_at`; customer previews from an unbound device show an
  empty quota view; the status endpoint's session snapshot omits
  `next_step` and disconnected responses carry no session snapshot.
* **Portal device management**: `POST /api/devices/{id}/unbind` always
  answers 403 `manage_in_dashboard` (removal belongs to the dashboard);
  `disconnect` of your own device is recorded as stop reason `logout`;
  `logout` reports `{stopped: true}` even when the session already ended.
* **Stats engine quirks** (§14, verified numerically):
  `revenue_minor` counts card activations only; `money.income_minor` adds
  priced grants (`subscriptions_minor`) and manual income; the current-period
  fixed-cost KPI sums *rounded per-day shares* (45000/31 → 1452/day) while
  the previous period and the category breakdown use the *rounded range
  share* (45000×7/31 → 10161); the heatmap rows are Go-weekday ordered
  (Sun=0) with entity-local hour buckets; `expenses_by_category` includes
  the fixed-cost spread, sorted by amount.
* **Rate limiter**: sliding 60-second window, 20 requests per source IP on
  the portal auth endpoints (429 + stop payload, no retry field).
* **Package names are unique** (409 `already_exists` on POST and PUT).
* **CLI details**: `sw db` numbers batches ordinally in its table;
  `sw voucher show` uppercases the state (`ACTIVE`); `sw logs` fails with
  the exact `logread` error on non-OpenWrt hosts.

## Payload files shipped verbatim

The portal (`portal/`), the procd init + hotplug scripts (`files/`) and
`install.sh` are the release payload of the original product, reused
byte-identical (they ship in the open inside the release tarball); the
dashboard SPA (`assets/ui`) was harvested from the reference binary's HTTP
interface. This guarantees a pixel-identical UI; the rebuild itself is the
Go daemon that implements every contract around them.

## Deviations from the original (deliberate)

1. **SQLite driver**: the original embeds the C amalgamation; this rebuild
   links the pure-Go driver (`modernc.org/sqlite`). Behavior, schema and
   WAL pragmas are identical; the pure driver lets one source tree
   cross-compile to armv7/arm64/x86_64 without a C toolchain.
2. **Symbol obfuscation** (garble-style name hashing) is not replicated —
   the PRD itself notes behavior, not obfuscation, is the contract.
3. **Cloud/FAS**: the offline contract is fully implemented (modes endpoint,
   outbox/node_command tables, `sw sync` no-op, FAS endpoints absent in
   local mode). The hosted Supabase side (outside the router) is out of
   scope of the shipped binary and stubbed to the observed local-mode
   behavior.
4. **`sw update apply`**: implements the GitHub check; the staged apply +
   auto-rollback is scaffolded in `internal/control` and exercised only in
   unit form (no live release server exists for the rebuild).

## Reproduce

```sh
scripts/e2e.sh    # requires the reference superwifi-linux-x86_64.tar.gz
```
