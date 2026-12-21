#!/usr/bin/env python3
"""Differential test: original superwifid baseline vs rebuild baseline.

Masks volatile values (UUIDs, timestamps, tokens, codes, host metrics) and
compares status codes, response shapes, field names AND field order.
"""
import json
import re
import sys

ORIG = sys.argv[1] if len(sys.argv) > 1 else "/tmp/sw-e2e/probe-original/baseline.json"
REB = sys.argv[2] if len(sys.argv) > 2 else "/tmp/sw-e2e/probe-rebuild/baseline.json"

UUID = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", re.I)
TS = re.compile(r"^\d{4}-\d{2}-\d{2}[T ]")
TOKEN = re.compile(r"^[A-Za-z0-9_-]{40,}$")
CODE = re.compile(r"^\d{4,16}$")
HEX64 = re.compile(r"^[0-9a-f]{64}\.(png|jpg|webp|bin)$")

VOLATILE_KEYS = {"uptime_seconds", "go_heap_mb", "mem_total_mb", "mem_available_mb",
                 "data_free_mb", "load_1m", "size", "retry_after_seconds"}
CODE_KEYS = {"code", "voucher_code", "binding_code"}


def norm_val(v, key=None):
    if key in CODE_KEYS and isinstance(v, str) and CODE.match(v):
        return "<code>"
    if key in VOLATILE_KEYS:
        return "<n>"
    if isinstance(v, str):
        if UUID.match(v):
            return "<uuid>"
        if HEX64.match(v):
            return "<hash>"
        if TS.match(v):
            return "<ts>"
        if TOKEN.match(v):
            return "<tok>"
        if v.startswith("bago_admin="):
            return "bago_admin=<tok>"
    return v


def norm(obj, key=None):
    if key == "heat" and isinstance(obj, list):
        total = sum(sum(row) for row in obj if isinstance(row, list))
        return f"<heat total={total}>"
    if isinstance(obj, dict):
        return {k: norm(v, k) for k, v in obj.items()}
    if isinstance(obj, list):
        return [norm(v, key) for v in obj]
    return norm_val(obj, key)


def norm_cli(text):
    text = text.replace("/home/z/my-project/work/lab-run/", "<lab>/").replace("/home/z/my-project/work/lab-run2/", "<lab>/")
    text = re.sub(r"voucher (show|pause|resume|revoke|reset-device) \d+", r"voucher \1 <code>", text)
    lines = []
    for line in text.splitlines():
        line = re.sub(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", "<uuid>", line)
        line = re.sub(r"\d{4}-\d{2}-\d{2}T[\d:.]+Z?", "<ts>", line)
        line = re.sub(r"\b\d+(\.\d+)?\b", "<n>", line)
        lines.append(line)
    return lines


def main():
    orig = json.load(open(ORIG))
    reb = json.load(open(REB))
    diffs = []

    o_steps = {s.get("name"): s for s in orig["steps"]}
    r_steps = {s.get("name"): s for s in reb["steps"]}
    for name, o in o_steps.items():
        r = r_steps.get(name)
        if r is None:
            diffs.append(f"[{name}] MISSING in rebuild")
            continue
        if o.get("status") != r.get("status"):
            diffs.append(f"[{name}] status {o.get('status')} != {r.get('status')}")
        if o.get("error") or r.get("error"):
            # network-level errors (captive probe timeouts) — compare presence only
            if bool(o.get("error")) != bool(r.get("error")):
                diffs.append(f"[{name}] error presence differs")
            continue
        # order-sensitive comparison of the normalized payloads
        oj = json.dumps(norm(o.get("resp")), ensure_ascii=False)
        rj = json.dumps(norm(r.get("resp")), ensure_ascii=False)
        if oj != rj:
            diffs.append(f"[{name}] response differs:\n  orig: {oj[:400]}\n  reb : {rj[:400]}")
        # headers that matter
        for h in ("Content-Type", "Cache-Control"):
            oh = (o.get("headers") or {}).get(h)
            rh = (r.get("headers") or {}).get(h)
            if oh != rh:
                diffs.append(f"[{name}] header {h}: {oh!r} != {rh!r}")
        for h in ("Content-Security-Policy",):
            oh = (o.get("headers") or {}).get(h)
            rh = (r.get("headers") or {}).get(h)
            if oh != rh:
                diffs.append(f"[{name}] header {h}:\n  orig: {oh!r}\n  reb : {rh!r}")

    for extra in set(r_steps) - set(o_steps):
        diffs.append(f"[{extra}] EXTRA in rebuild (not run against original)")

    # CLI comparison (order-sensitive, shape-level)
    def cli_key(cmd):
        return re.sub(r"voucher (show|pause|resume|revoke|reset-device) \d+", r"voucher \1 <code>", cmd)
    o_cli = {cli_key(c["cmd"]): c for c in orig["cli"]}
    r_cli = {cli_key(c["cmd"]): c for c in reb["cli"]}
    for cmd, o in o_cli.items():
        r = r_cli.get(cmd)
        if r is None:
            diffs.append(f"[CLI {cmd}] MISSING")
            continue
        if o["exit"] != r["exit"]:
            diffs.append(f"[CLI {cmd}] exit {o['exit']} != {r['exit']}")
        ol, rl = norm_cli(o["stdout"]), norm_cli(r["stdout"])
        if ol != rl:
            for i, (a, b) in enumerate(zip(ol, rl)):
                if a != b:
                    diffs.append(f"[CLI {cmd}] line {i+1}:\n  orig: {a}\n  reb : {b}")
                    break
            else:
                diffs.append(f"[CLI {cmd}] line count {len(ol)} != {len(rl)}")

    if not diffs:
        print("PERFECT: all steps match (status, shape, field order, headers, CLI)")
        return 0
    print(f"{len(diffs)} DIFFERENCES:\n")
    for d in diffs:
        print(d)
        print()
    return 1


if __name__ == "__main__":
    sys.exit(main())
