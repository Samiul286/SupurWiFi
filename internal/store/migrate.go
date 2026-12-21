package store

// The migration steps reproduce the original schema byte-for-byte:
// the final sqlite_master SQL text equals the shipped release's databases
// (core.db v10, runtime.db v4), including the ALTER-appended columns.
// The base tables for quota_grant and access_device end with a trailing
// newline before the closing paren so the guarded ALTERs below append in
// exactly the same layout the original engine produced.

var coreMigrations = [][]string{
        { // v1 — business core
                `CREATE TABLE entity (
  id text primary key, name text not null, time_zone text not null default 'Africa/Cairo',
  currency text not null default 'EGP', portal_revisit_hours integer not null default 24,
  settings_json text not null default '{}', rev integer not null default 0
)`,
                `CREATE TABLE customer_account (
  id text primary key, username text not null, display_name text, password_hash text not null,
  max_devices integer not null default 2, download_bps integer not null, upload_bps integer not null,
  schedule_json text, active integer not null default 1, deleted integer not null default 0, rev integer not null default 0
)`,
                `CREATE UNIQUE INDEX customer_username on customer_account(username) where deleted = 0`,
                `CREATE TABLE quota_grant (
  id text primary key, customer_id text not null, limit_bytes integer not null, starts_at integer not null,
  expires_at integer not null, active integer not null default 1, deleted integer not null default 0, rev integer not null default 0,
  local_consumed integer not null default 0, others_consumed integer not null default 0, usage_dirty integer not null default 0
)`,
                `CREATE INDEX quota_grant_customer on quota_grant(customer_id, expires_at)`,
                `CREATE TABLE access_device (
  id text primary key, customer_id text not null, device_mac text not null, label text,
  role text not null default 'secondary', active integer not null default 1, last_seen_at integer,
  rev integer not null default 0, dirty integer not null default 0
)`,
                `CREATE INDEX access_device_by_mac on access_device(device_mac) where active = 1`,
                `CREATE TABLE access_restriction (
  id text primary key, voucher_id text, customer_id text, device_mac text, reason text not null default 'banned',
  expires_at integer, active integer not null default 1, deleted integer not null default 0, rev integer not null default 0
)`,
                `CREATE TABLE node_command (
  id text primary key, kind text not null, session_id text, device_mac text,
  done integer not null default 0, ack_dirty integer not null default 0
)`,
                `CREATE TABLE local_secret (name text primary key, value blob not null)`,
                `CREATE TABLE sync_state (key text primary key, value text not null)`,
                `CREATE TABLE outbox_op (op_id text primary key, action text not null, args_json text not null, created_at integer not null)`,
                `CREATE TABLE admin_user (
  id text primary key, username text not null, password_hash text not null,
  role text not null check (role in ('owner','operator','viewer')), active integer not null default 1,
  created_at integer not null, password_changed_at integer not null
)`,
                `CREATE UNIQUE INDEX admin_username on admin_user(username)`,
        },
        { // v2 — guarded column additions + slot uniqueness
                `alter table quota_grant add column price_minor integer not null default 0`,
                `alter table access_device add column device_type text not null default 'mobile'`,
                `alter table access_device add column binding_code text`,
                `CREATE UNIQUE INDEX access_device_mac on access_device(customer_id, device_mac) where active = 1 and device_mac <> ''`,
                `CREATE UNIQUE INDEX access_device_code on access_device(customer_id, binding_code) where active = 1 and binding_code is not null`,
        },
        { // v3 — finance core
                `CREATE TABLE finance_entry (
  id text primary key, direction text not null check (direction in ('income','expense')), category text not null,
  amount_minor integer not null check (amount_minor > 0), day text not null, note text not null default '',
  created_at integer not null, deleted integer not null default 0
)`,
                `CREATE INDEX finance_entry_day on finance_entry(day) where deleted = 0`,
                `CREATE TABLE recurring_cost (
  id text primary key, category text not null, name text not null default '', amount_minor integer not null check (amount_minor > 0),
  starts_on text not null, ends_on text, created_at integer not null
)`,
                `CREATE INDEX quota_grant_usage_dirty on quota_grant(id) where usage_dirty = 1`,
                `CREATE INDEX quota_grant_priced on quota_grant(starts_at) where deleted = 0 and price_minor > 0`,
                `CREATE INDEX access_restriction_mac on access_restriction(device_mac) where active = 1 and deleted = 0 and device_mac is not null`,
                `CREATE INDEX access_restriction_voucher on access_restriction(voucher_id) where active = 1 and deleted = 0 and voucher_id is not null`,
                `CREATE INDEX access_restriction_customer on access_restriction(customer_id) where active = 1 and deleted = 0 and customer_id is not null`,
        },
        { // v4 — per-package card designs
                `CREATE TABLE card_design (package_id text primary key, design_json text not null, updated_at integer not null)`,
        },
        { // v5 — prepaid packages
                `CREATE TABLE "package" (
  id integer primary key check (id between 1000001 and 9999999),
  name text not null, download_bps integer not null, upload_bps integer not null,
  limit_bytes integer, duration_seconds integer, price_minor integer not null default 0,
  schedule_json text, archived integer not null default 0, deleted integer not null default 0, rev integer not null default 0
)`,
        },
        { // v6 — voucher batches
                `CREATE TABLE "voucher_batch" (
  id integer primary key check (id between 1000001 and 9999999),
  package_id integer not null, name text not null, voucher_count integer not null,
  price_minor integer not null default 0, active integer not null default 1, archived integer not null default 0,
  deleted integer not null default 0, created_at integer not null, rev integer not null default 0
)`,
        },
        { // v7 — vouchers (codes only ever stored as digest + cipher)
                `CREATE TABLE "voucher" (
  id text primary key, batch_id integer not null, package_id integer not null, code_digest blob not null, code_cipher blob,
  label text not null default 'Voucher', download_bps integer not null, upload_bps integer not null,
  limit_bytes integer, duration_seconds integer, price_minor integer not null default 0, schedule_json text,
  valid_until integer not null, status text not null default 'ready' check (status in ('ready','paused','revoked')),
  bound_mac text, punched_at integer, expires_at integer, deleted integer not null default 0, rev integer not null default 0,
  local_consumed integer not null default 0 check (local_consumed >= 0),
  others_consumed integer not null default 0 check (others_consumed >= 0),
  usage_dirty integer not null default 0, punch_dirty integer not null default 0
)`,
        },
        { // v8 — batch printing/service cost links
                `CREATE TABLE "batch_cost" (entry_id text primary key, batch_id integer not null)`,
        },
        { // v9 — batch + voucher lookup indexes
                `CREATE INDEX voucher_batch_list on voucher_batch(archived, created_at) where deleted = 0`,
                `CREATE INDEX batch_cost_batch on batch_cost(batch_id)`,
                `CREATE UNIQUE INDEX voucher_digest on voucher(code_digest)`,
                `CREATE INDEX voucher_bound on voucher(bound_mac) where bound_mac is not null`,
                `CREATE INDEX voucher_batch_id on voucher(batch_id)`,
                `CREATE INDEX voucher_punched on voucher(punched_at) where punched_at is not null`,
                `CREATE INDEX voucher_package on voucher(package_id)`,
        },
        { // v10 — dirty-tracking indexes for the RAM→flash pipeline
                `CREATE INDEX voucher_usage_dirty on voucher(id) where usage_dirty = 1`,
                `CREATE INDEX voucher_punch_dirty on voucher(id) where punch_dirty = 1`,
        },
}

var runtimeMigrations = [][]string{
        { // v1 — security + dashboard sessions
                `CREATE TABLE security_event (
  id text primary key, kind text not null, detail_json text not null default '{}', occurred_at integer not null, dirty integer not null default 1
)`,
                `CREATE TABLE admin_session (
  token_hash blob primary key, admin_id text not null, csrf_hash blob not null,
  created_at integer not null, last_seen_at integer not null, ip text
)`,
                `CREATE INDEX admin_session_admin on admin_session(admin_id)`,
                `CREATE INDEX security_event_dirty on security_event(id) where dirty = 1`,
        },
        { // v2 — device sessions
                `CREATE TABLE "session" (
  id text primary key, principal_kind text not null, principal_id text not null, package_id integer,
  device_mac text not null, device_ip text, status text not null, stop_reason text,
  download_bps integer, upload_bps integer, upload_bytes integer not null default 0, download_bytes integer not null default 0,
  started_at integer not null, last_seen_at integer, ended_at integer, revisit_at integer, dirty integer not null default 1
)`,
                `CREATE UNIQUE INDEX one_active_mac on session(device_mac) where status = 'active'`,
                `CREATE UNIQUE INDEX one_active_voucher on session(principal_id) where status = 'active' and principal_kind = 'voucher'`,
        },
        { // v3 — session history indexes (creation order verified live)
                `CREATE INDEX session_ended on session(ended_at) where status <> 'active'`,
                `CREATE INDEX session_started on session(started_at)`,
                `CREATE INDEX session_dirty on session(id) where dirty = 1`,
        },
        { // v4 — daily usage rollups (statistics source)
                `CREATE TABLE "usage_daily" (
  day text not null, principal_kind text not null, principal_id text not null, device_mac text not null, package_id integer,
  upload_bytes integer not null default 0, download_bytes integer not null default 0, dirty integer not null default 1,
  primary key (day, principal_kind, principal_id, device_mac)
)`,
                `CREATE INDEX usage_daily_dirty on usage_daily(day) where dirty = 1`,
        },
}
