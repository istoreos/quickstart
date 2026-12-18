#!/usr/bin/env python3
"""Exercise one explicit Docker data-root mode on the dedicated storage VM.

The caller chooses the target and mode. This script reads an existing root
session over SSH, never prints it, and reports a durable task's final state.
"""
import argparse
import json
import secrets
import subprocess
import time
import urllib.request

HOST = "192.168.30.7"
BASE = f"http://{HOST}/cgi-bin/luci/istore/storage/v1/"


def session():
    raw = subprocess.check_output(["ssh", "-o", "BatchMode=yes", f"root@{HOST}", "ubus call session list"], text=True)
    decoder = json.JSONDecoder()
    while raw.strip():
        value, end = decoder.raw_decode(raw.lstrip())
        if value.get("data", {}).get("username") == "root":
            return value["ubus_rpc_session"]
        raw = raw.lstrip()[end:]
    raise RuntimeError("No authenticated root session on test VM")


def call(path, body=None):
    headers = {"Cookie": "sysauth_http=" + session()}
    data = None if body is None else json.dumps(body, separators=(",", ":")).encode()
    if data is not None:
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(BASE + path, data=data, headers=headers, method="GET" if data is None else "POST")
    with urllib.request.urlopen(request, timeout=120) as response:
        value = json.load(response)
    if value.get("success") != 0:
        raise RuntimeError(value.get("detail") or value.get("error") or str(value))
    return value["result"]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--mount", required=True)
    parser.add_argument("--mode", required=True, choices=["copy", "switch", "replace"])
    parser.add_argument("--apply", action="store_true")
    args = parser.parse_args()
    target = args.mount + "/docker"
    resources = call("inventory/?refresh=1")["resources"]
    matches = [r for r in resources if r["kind"] == "filesystem" and args.mount in r.get("mounts", []) and r.get("filesystem") == "ext4"]
    if len(matches) != 1:
        raise RuntimeError("Target mount does not identify one EXT4 filesystem")
    before = call("docker/")
    draft = {"kind": "migrate", "mode": args.mode, "resourceId": matches[0]["id"], "mountPoint": args.mount, "path": target}
    preview = call("docker/plans/", draft)
    if preview["mode"] != args.mode or preview["target"]["path"] != target:
        raise RuntimeError("Plan changed the requested operation")
    print(json.dumps({"before": before["runtime"]["path"], "mode": args.mode, "target": target, "targetContents": preview["targetContents"], "backupPath": preview.get("backupPath"), "requiredBytes": preview["requiredBytes"]}, ensure_ascii=False), flush=True)
    if not args.apply:
        return
    task = call("docker/apply/", {"plan": preview["plan"], "idempotencyKey": secrets.token_hex(16), "confirmation": target, "acknowledged": True})
    deadline = time.monotonic() + 360
    while time.monotonic() < deadline:
        task = call("task/?id=" + task["id"])
        if task["state"] not in ("queued", "running"):
            break
        time.sleep(2)
    if task["state"] != "succeeded":
        raise RuntimeError("Task did not succeed: " + json.dumps({"state": task["state"], "error": task.get("error"), "steps": task.get("steps")}, ensure_ascii=False))
    after = call("docker/")
    if not after["ready"] or after["runtime"]["path"] != target or after["handoff"]["phase"] != "active":
        raise RuntimeError("Task succeeded without a verified Docker runtime")
    print(json.dumps({"task": task["id"], "state": task["state"], "ready": after["ready"], "dataRoot": after["runtime"]["path"], "containers": after["runtime"]["containers"]}, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
