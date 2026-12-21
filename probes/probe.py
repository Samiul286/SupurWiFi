#!/usr/bin/env python3
"""SuperWiFi behavioral baseline probe.

Exercises the ORIGINAL superwifid (mock platform) end to end and records every
request/response so the rebuild can be differentially tested against it.

Env overrides: BAGO_LAB, BAGO_OUT, BAGO_ADMIN_BASE, BAGO_PORTAL_BASE, BAGO_PORTAL2.
"""
import http.cookiejar
import json
import os
import re
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

LAB = os.environ.get("BAGO_LAB", "/tmp/sw-e2e/lab-ref")
OUT = os.environ.get("BAGO_OUT", "/tmp/sw-e2e/probe-original")
ADMIN = os.environ.get("BAGO_ADMIN_BASE", "http://127.0.0.1:8443")
PORTAL = os.environ.get("BAGO_PORTAL_BASE", "http://127.0.0.1:8080")
PORTAL2 = os.environ.get("BAGO_PORTAL2", "http://127.0.0.2:8080")
SOCK = os.environ.get("BAGO_SOCK", os.path.join(LAB, "control.sock"))

steps = []
cli_log = []


def save():
    with open(os.path.join(OUT, "baseline.json"), "w") as f:
        json.dump({"steps": steps, "cli": cli_log}, f, ensure_ascii=False, indent=1)


def cli(args, stdin=None):
    cmd = ["./sw", "--socket", SOCK] + args
    p = subprocess.run(cmd, cwd=LAB, input=stdin, capture_output=True, text=True, timeout=60)
    entry = {"cmd": "sw " + " ".join(args), "stdout": p.stdout, "stderr": p.stderr, "exit": p.returncode}
    cli_log.append(entry)
    print(f"  CLI {' '.join(args)} -> exit {p.returncode}")
    return p


class Client:
    def __init__(self, base, host=None):
        self.base = base
        self.host = host
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(self.jar))
        self.csrf = None
        self.last = None

    def sync_csrf(self, name="csrf_sync"):
        """GET /auth/me and adopt the fresh rolling CSRF token."""
        st, r = self.req(name, "GET", "/admin/api/v1/auth/me")
        if r and isinstance(r, dict) and "csrf_token" in r:
            self.csrf = r["csrf_token"]

    def req(self, name, method, path, body=None, headers=None, raw=False):
        url = self.base + path
        data = None
        hdrs = {"Content-Type": "application/json"}
        if self.host:
            hdrs["Host"] = self.host
        if self.csrf and method in ("POST", "PUT", "PATCH", "DELETE"):
            hdrs["X-CSRF-Token"] = self.csrf
        if headers:
            hdrs.update(headers)
        if body is not None:
            data = body.encode() if isinstance(body, str) else json.dumps(body).encode()
        r = urllib.request.Request(url, data=data, headers=hdrs, method=method)
        entry = {"name": name, "method": method, "path": path}
        if body is not None:
            entry["req"] = body if isinstance(body, str) else body
        try:
            resp = self.opener.open(r, timeout=20)
            status, rbody, rheaders = resp.status, resp.read(), dict(resp.headers)
        except urllib.error.HTTPError as e:
            status, rbody, rheaders = e.code, e.read(), dict(e.headers)
        except Exception as e:  # network error
            entry["error"] = str(e)
            steps.append(entry)
            print(f"  {name} NET-ERR {e}")
            return None, None
        try:
            parsed = json.loads(rbody) if rbody else None
        except Exception:
            parsed = rbody[:400].decode("utf-8", "replace")
        entry["status"] = status
        entry["headers"] = {k: v for k, v in rheaders.items()
                            if k.lower() in ("content-type", "cache-control", "set-cookie", "location",
                                              "content-disposition", "x-bago-mode", "content-security-policy")}
        entry["resp"] = parsed if not raw else f"<{len(rbody)} bytes>"
        steps.append(entry)
        self.last = (status, parsed)
        print(f"  {name} {status} {json.dumps(parsed, ensure_ascii=False)[:110] if not raw else ''}")
        return status, parsed


def wait_port(port, timeout=30):
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            s = socket.create_connection(("127.0.0.1", port), 1)
            s.close()
            return True
        except OSError:
            time.sleep(0.4)
    return False


def main():
    os.makedirs(OUT, exist_ok=True)
    admin = Client(ADMIN)
    dev1 = Client(PORTAL)
    dev2 = Client(PORTAL2)

    print("== portal basics")
    admin.req("p_healthz", "GET", "/healthz", headers={"X-CSRF-Token": ""})
    dev1.req("portal_healthz", "GET", "/healthz")
    dev1.req("portal_config", "GET", "/api/portal-config")
    dev1.req("known_device", "GET", "/api/known-device")
    dev1.req("status_anon", "GET", "/api/status")
    dev1.req("probe_404", "GET", "/api/doctor-nonexistent")
    for probe in ("/generate_204", "/gen_204", "/hotspot-detect.html",
                  "/library/test/success.html", "/connect-test.txt", "/redirect"):
        dev1.req("probe_" + probe.strip("/").replace("/", "_"), "GET", probe, raw=False)
    dev1.req("portal_index", "GET", "/portal/index.html", raw=True)
    dev1.req("portal_css", "GET", "/portal/portal.css", raw=True)
    dev1.req("portal_dir", "GET", "/portal/", raw=True)
    dev1.req("portal_root", "GET", "/", raw=True)

    print("== admin auth")
    admin.req("a_login_bad", "POST", "/admin/api/v1/auth/login",
              {"username": "admin", "password": "wrongpass"})
    st, r = admin.req("a_login", "POST", "/admin/api/v1/auth/login",
                      {"username": "admin", "password": "LabPass99"})
    if r and isinstance(r, dict) and "csrf_token" in r:
        admin.csrf = r["csrf_token"]
    admin.req("a_me", "GET", "/admin/api/v1/auth/me")
    if admin.last and isinstance(admin.last[1], dict) and "csrf_token" in admin.last[1]:
        admin.csrf = admin.last[1]["csrf_token"]  # rolling token: latest auth call wins
    admin.req("a_status", "GET", "/admin/api/v1/system/status")
    admin.req("a_modes", "GET", "/admin/api/v1/modes")
    admin.req("a_host_rejected", "GET", "/healthz", headers={"Host": "evil.example"})
    admin.req("a_404", "GET", "/admin/api/v1/nonexistent")

    print("== packages")
    admin.req("pkg_list", "GET", "/admin/api/v1/packages")
    admin.req("pkg_no_csrf", "POST", "/admin/api/v1/packages",
              {"name": "X", "download_bps": 1, "upload_bps": 1, "price_minor": 0},
              headers={"X-CSRF-Token": ""})
    st, r = admin.req("pkg_create", "POST", "/admin/api/v1/packages",
                      {"name": "10GB Test", "download_bps": 8000000, "upload_bps": 2000000,
                       "limit_bytes": 10737418240, "duration_seconds": 86400,
                       "price_minor": 2500, "schedule": None})
    admin.req("pkg_list2", "GET", "/admin/api/v1/packages")
    admin.req("pkg_archived", "GET", "/admin/api/v1/packages?archived=1")
    admin.req("pkg_badname", "POST", "/admin/api/v1/packages",
              {"name": "ab", "download_bps": 1, "upload_bps": 1, "price_minor": 0})

    print("== batches & vouchers")
    st, r = admin.req("batch_create", "POST", "/admin/api/v1/batches",
                      {"package_id": 1000001, "name": "batch 1", "count": 5, "code_length": 8,
                       "valid_days": 3650, "cost": {"amount_minor": 1500, "category": "printing"}})
    codes = []
    if r and isinstance(r.get("result"), dict):
        codes = [v["code"] for v in r["result"].get("vouchers", [])]
    admin.req("batch_list", "GET", "/admin/api/v1/batches")
    admin.req("batch_codes", "GET", "/admin/api/v1/batches/1000001/codes")
    if codes:
        admin.req("voucher_search", "GET", "/admin/api/v1/vouchers?q=" + codes[0])
    admin.req("voucher_by_batch", "GET", "/admin/api/v1/vouchers?batch=1000001&limit=1000")
    admin.req("voucher_search_short", "GET", "/admin/api/v1/vouchers?q=12")

    print("== customers")
    st, r = admin.req("cust_create", "POST", "/admin/api/v1/customers",
                      {"username": "ahmed", "password": "Ahmed12345", "display_name": "Ahmed Mohamed",
                       "max_devices": 2, "download_bps": 6000000, "upload_bps": 1500000,
                       "schedule": None})
    cust_id = r["result"]["id"] if r and isinstance(r.get("result"), dict) else None
    admin.req("cust_dup", "POST", "/admin/api/v1/customers",
              {"username": "ahmed", "password": "Ahmed12345", "max_devices": 2,
               "download_bps": 1, "upload_bps": 1})
    admin.req("cust_baduser", "POST", "/admin/api/v1/customers",
              {"username": "AB", "password": "Ahmed12345", "max_devices": 2,
               "download_bps": 1, "upload_bps": 1})
    admin.req("cust_badpass", "POST", "/admin/api/v1/customers",
              {"username": "sara", "password": "short", "max_devices": 2,
               "download_bps": 1, "upload_bps": 1})
    if cust_id:
        admin.req("grant_create", "POST", f"/admin/api/v1/customers/{cust_id}/grants",
                  {"limit_bytes": 10737418240, "days": 30, "price_minor": 5000})
    admin.req("cust_list", "GET", "/admin/api/v1/customers")
    admin.req("sessions_empty", "GET", "/admin/api/v1/sessions")

    print("== portal voucher flow (dev1 127.0.0.1)")
    if codes:
        dev1.req("v_preview_bad", "POST", "/api/preview",
                 {"kind": "voucher", "voucher_code": "00000000", "request_id": str(uuid.uuid4())})
        rid = str(uuid.uuid4())
        st, r = dev1.req("v_preview", "POST", "/api/preview",
                         {"kind": "voucher", "voucher_code": codes[0], "request_id": rid})
        dev1.req("v_login", "POST", "/api/login",
                 {"kind": "voucher", "voucher_code": codes[0], "request_id": rid})
        dev1.req("v_status", "GET", "/api/status")
        dev1.req("v_connections", "GET", "/api/connections")
        dev1.req("v_devices_401", "GET", "/api/devices")
        # second device tries same code
        rid2 = str(uuid.uuid4())
        dev2.req("v_preview_dev2", "POST", "/api/preview",
                 {"kind": "voucher", "voucher_code": codes[0], "request_id": rid2})
        # admin kick the live session
        st, sess = admin.req("sess_list", "GET", "/admin/api/v1/sessions")
        live = [s for s in (sess or []) if s.get("status") == "active"]
        if live:
            admin.req("sess_kick", "POST", f"/admin/api/v1/sessions/{live[0]['id']}/kick", {})
        dev1.req("v_status_kicked", "GET", "/api/status")
        # reset device binding, then dev2 uses the card
        vid = None
        st, vs = admin.req("voucher_for_reset", "GET", "/admin/api/v1/vouchers?q=" + codes[0])
        if vs and isinstance(vs, list) and vs:
            vid = vs[0].get("id")
        if vid:
            admin.req("v_reset_device", "POST", f"/admin/api/v1/vouchers/{vid}/reset-device", {})
        rid3 = str(uuid.uuid4())
        dev2.req("v_preview_dev2_unbound", "POST", "/api/preview",
                 {"kind": "voucher", "voucher_code": codes[0], "request_id": rid3})
        dev2.req("v_login_dev2", "POST", "/api/login",
                 {"kind": "voucher", "voucher_code": codes[0], "request_id": rid3})
        dev2.req("v_status_dev2", "GET", "/api/status")
        dev2.req("v_logout_dev2", "POST", "/api/logout", {})
        dev2.req("v_status_after_logout", "GET", "/api/status")

    print("== portal customer flow")
    rid = str(uuid.uuid4())
    dev1.req("c_preview_nopass", "POST", "/api/preview",
             {"kind": "customer", "username": "ahmed", "request_id": rid})
    dev1.req("c_preview_badpass", "POST", "/api/preview",
             {"kind": "customer", "username": "ahmed", "password": "wrong",
              "request_id": str(uuid.uuid4())})
    rid = str(uuid.uuid4())
    dev1.req("c_preview", "POST", "/api/preview",
             {"kind": "customer", "username": "ahmed", "password": "Ahmed12345", "request_id": rid})
    dev1.req("c_login", "POST", "/api/login",
             {"kind": "customer", "username": "ahmed", "password": "Ahmed12345", "request_id": rid})
    st, r = dev1.req("c_devices", "GET", "/api/devices")
    st, r = dev1.req("c_add_device", "POST", "/api/devices",
                     {"name": "Tab", "device_type": "tablet", "request_id": str(uuid.uuid4())})
    slot_id, binding_code = None, None
    if r and isinstance(r, dict):
        d = r.get("device") or r.get("result") or {}
        slot_id = d.get("id")
        binding_code = d.get("binding_code")
    if not slot_id and r and isinstance(r, dict):
        # maybe returns {devices:[...]} — refetch
        st, r2 = dev1.req("c_devices2", "GET", "/api/devices")
        for d in (r2 or {}).get("devices", []):
            if not d.get("bound"):
                slot_id, binding_code = d["id"], d.get("binding_code")
    rid4 = str(uuid.uuid4())
    if binding_code:
        dev2.req("c_login_dev2", "POST", "/api/login",
                 {"kind": "customer", "username": "ahmed", "password": "Ahmed12345",
                  "binding_code": binding_code, "request_id": rid4})
    else:
        dev2.req("c_login_dev2_nobind", "POST", "/api/login",
                 {"kind": "customer", "username": "ahmed", "password": "Ahmed12345",
                  "request_id": rid4})
    st, r2 = dev2.req("c_devices_dev2", "GET", "/api/devices")
    if slot_id:
        dev1.req("c_rename_device", "PATCH", f"/api/devices/{slot_id}",
                 {"name": "Tab 2", "device_type": "tablet", "request_id": str(uuid.uuid4())})
        dev1.req("c_make_primary", "POST", f"/api/devices/{slot_id}/primary", {})
        dev1.req("c_unbind", "POST", f"/api/devices/{slot_id}/unbind", {})
    dev1.req("c_connections", "GET", "/api/connections")
    dev1.req("c_disconnect", "POST", "/api/disconnect", {"scope": "all"})
    dev1.req("c_status", "GET", "/api/status")
    dev1.req("c_logout", "POST", "/api/logout", {})

    print("== restrictions / finance / stats")
    st, r = admin.req("restr_add", "POST", "/admin/api/v1/restrictions",
                      {"target_kind": "mac", "target": "02:00:aa:bb:cc:dd",
                       "reason": "misuse", "minutes": 60})
    st, r = admin.req("restr_list", "GET", "/admin/api/v1/restrictions")
    rid = None
    if isinstance(r, list) and r:
        rid = r[0]["id"]
    if rid:
        admin.req("restr_del", "DELETE", f"/admin/api/v1/restrictions/{rid}")
    admin.req("finance_get", "GET", "/admin/api/v1/finance")
    admin.req("finance_entry", "POST", "/admin/api/v1/finance/entries",
              {"direction": "expense", "category": "internet", "amount_minor": 45000,
               "day": "2026-12-20", "note": "adsl december"})
    admin.req("finance_recurring", "POST", "/admin/api/v1/finance/recurring",
              {"category": "internet", "amount_minor": 45000, "starts_on": "2026-11-01"})
    admin.req("stats_overview", "GET", "/admin/api/v1/stats/overview?days=7")
    for period in ("today", "7d", "30d", "month"):
        admin.req(f"stats_{period}", "GET", f"/admin/api/v1/stats/report?period={period}")

    print("== designs / assets / admins / portal / family")
    admin.req("designs_get", "GET", "/admin/api/v1/designs")
    design = {"v": 1, "tpl": "grid_20", "look": "plain", "radius": 45, "frame": False,
              "frameW": 3, "frameR": 12, "frameC": "", "bg": "", "paper": "#ffffff",
              "accent": "#1f6fb2", "ink": "#0f1b2d", "codeBg": "#ffffff", "codeFrame": True,
              "codeFw": 2, "size": 100, "y": 70, "showName": True, "showInfo": True,
              "showPrice": False, "footer": "01000000000", "logo": "",
              "showTop": True, "yTop": 10, "kTop": 100, "yInfo": 27, "kInfo": 100,
              "showFoot": True, "yFoot": 93, "kFoot": 100}
    admin.req("design_put", "PUT", "/admin/api/v1/designs/1000001", design)
    admin.req("designs_get2", "GET", "/admin/api/v1/designs")
    admin.req("design_reset", "PUT", "/admin/api/v1/designs/1000001", None)
    admin.req("designs_get3", "GET", "/admin/api/v1/designs")
    png = ("data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAf"
           "FcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
    st, r = admin.req("asset_post", "POST", "/admin/api/v1/assets", {"data": png})
    if r and isinstance(r, dict) and "id" in r:
        admin.req("asset_get", "GET", f"/admin/api/v1/assets/{r['id']}", raw=True)
    admin.req("admins_get", "GET", "/admin/api/v1/admins")
    st, r = admin.req("admin_create", "POST", "/admin/api/v1/admins",
                      {"username": "viewer1", "password": "Viewer12345", "role": "viewer"})
    viewer_id = r.get("result", {}).get("id") if r and isinstance(r.get("result"), dict) else None
    if viewer_id:
        admin.req("admin_patch", "PATCH", f"/admin/api/v1/admins/{viewer_id}", {"active": False})
        admin.req("admin_patch2", "PATCH", f"/admin/api/v1/admins/{viewer_id}", {"active": True})
    st, r = admin.req("portal_get", "GET", "/admin/api/v1/portal")
    if r and isinstance(r, dict):
        r2 = dict(r)
        r2["title"] = "Sunrise WiFi"
        r2["reminder_text"] = "تذكير"
        admin.req("portal_put", "PUT", "/admin/api/v1/portal", r2)
    admin.req("portal_get2", "GET", "/admin/api/v1/portal")
    admin.req("family_get", "GET", "/admin/api/v1/family")
    admin.req("family_put", "PUT", "/admin/api/v1/family", {"enabled": True, "provider": "cloudflare"})
    admin.req("family_put2", "PUT", "/admin/api/v1/family", {"enabled": True, "provider": "cleanbrowsing"})
    admin.req("family_get2", "GET", "/admin/api/v1/family")

    print("== viewer role gate")
    v = Client(ADMIN)
    st, r = v.req("v_login", "POST", "/admin/api/v1/auth/login",
                  {"username": "viewer1", "password": "Viewer12345"})
    if r and isinstance(r, dict) and "csrf_token" in r:
        v.csrf = r["csrf_token"]
    v.req("v_me", "GET", "/admin/api/v1/auth/me")
    if v.last and isinstance(v.last[1], dict) and "csrf_token" in v.last[1]:
        v.csrf = v.last[1]["csrf_token"]
    v.req("v_status", "GET", "/admin/api/v1/system/status")
    v.req("v_pkg_forbidden", "POST", "/admin/api/v1/packages",
          {"name": "Nope", "download_bps": 1, "upload_bps": 1, "price_minor": 0})
    v.req("v_finance_forbidden", "GET", "/admin/api/v1/finance")
    v.req("v_password", "POST", "/admin/api/v1/auth/password", {"password": "Viewer54321"})
    v.req("v_me_after", "GET", "/admin/api/v1/auth/me")
    st, r = v.req("v_login_new", "POST", "/admin/api/v1/auth/login",
                  {"username": "viewer1", "password": "Viewer54321"})
    if r and isinstance(r, dict) and "csrf_token" in r:
        v.csrf = r["csrf_token"]
    v.req("v_me_new", "GET", "/admin/api/v1/auth/me")
    v.req("v_logout", "POST", "/admin/api/v1/auth/logout", {})

    print("== rate limit probe (portal preview)")
    time.sleep(62)  # let the previous window expire for a deterministic measurement
    first429 = None
    n429 = 0
    for i in range(25):
        try:
            rr = urllib.request.Request(PORTAL + "/api/preview",
                                        data=json.dumps({"kind": "voucher", "voucher_code": "00000000",
                                                          "request_id": str(uuid.uuid4())}).encode(),
                                        headers={"Content-Type": "application/json"}, method="POST")
            with urllib.request.urlopen(rr, timeout=10) as resp:
                code_ = resp.status
        except urllib.error.HTTPError as e:
            code_ = e.code
        if code_ == 429:
            n429 += 1
            if first429 is None:
                first429 = i + 1
    steps.append({"name": "rate_limit", "first_429_at": first429, "total_429": n429, "requests": 25})
    print(f"  rate_limit first429={first429} total429={n429}")

    print("== admin logout + ca")
    admin.req("ca_crt", "GET", "/bago-ca.crt", raw=True)
    admin.req("a_logout", "POST", "/admin/api/v1/auth/logout", {})
    admin.req("a_me_after_logout", "GET", "/admin/api/v1/auth/me")

    print("== CLI captures")
    cli(["--json", "status"])
    cli(["db"])
    cli(["doctor"])
    cli(["sessions", "list"])
    if codes:
        cli(["voucher", "show", codes[0]])
        cli(["voucher", "pause", codes[0]])
        cli(["voucher", "resume", codes[0]])
    cli(["restrictions", "list"])
    cli(["allow", "list"])
    cli(["family", "status"])
    cli(["version"])
    cli(["logs", "5"])

    save()
    print(f"\nbaseline saved: {len(steps)} HTTP steps, {len(cli_log)} CLI calls -> {OUT}/baseline.json")


if __name__ == "__main__":
    sys.exit(main())
