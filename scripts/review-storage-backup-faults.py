#!/usr/bin/env python3
"""Closed-scope VM faults through production backup/task/attention services."""
import argparse
import json
import re
import shlex
import subprocess
import time
import urllib.parse
import urllib.request
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument("--case", choices=("missing", "full", "view", "cancel", "crash", "control"), required=True)
parser.add_argument("--run-id", default="v1")
parser.add_argument("--output", required=True)
args = parser.parse_args()
if not __debug__:
    parser.error("qualification requires assertions")
if not re.fullmatch(r"[a-z0-9-]{1,24}", args.run_id):
    parser.error("invalid stable run identity")
out = Path(args.output)
out.mkdir(parents=True, exist_ok=True)
base = "http://127.0.0.1:15189/cgi-bin/luci/istore/storage/v1/"
ssh = ["ssh", "-o", "BatchMode=yes", "root@192.168.30.7"]
tools = "/etc/quickstart/storage/m10-3d0a-tools"
point_id = "5141ee41aa0acafb1515f42e95f0c574"
key = "m10-3d0a-backup-fault-" + args.case + "-" + args.run_id


def save(name, value):
    (out / (name + ".json")).write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n")


def remote(*argv, timeout=180):
    return subprocess.check_output(ssh + [shlex.join(argv)], timeout=timeout)


def probe(mode):
    return json.loads(remote(tools + "/quickstart-storage-protection-lab", mode))


def request(path, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode()
    req = urllib.request.Request(base + path, data, {"Content-Type": "application/json", "X-Quickstart-Storage-Lab": "3d0a"})
    response = json.load(urllib.request.urlopen(req, timeout=150))
    assert response.get("success") == 0, response
    return response["result"]


def read_task(task_id):
    return request("task/?" + urllib.parse.urlencode({"id": task_id}))


def assert_gate_alive(gate, task_id):
    # Check the kernel start time as well as PID to reject a reused PID.
    stat = remote("cat", "/proc/" + gate["pid"] + "/stat", timeout=10).decode()
    assert stat.rsplit(") ", 1)[1].split()[19] == gate["startTicks"], "gate process identity changed"
    assert read_task(task_id)["state"] == "running", "task exited before the fault boundary"


previous = request("task-by-key/?" + urllib.parse.urlencode({"key": key}))
if previous["state"] == "found":
    task = previous["task"]
else:
    inventory = request("inventory/")

    def filesystem(uuid):
        matches = [r["id"] for r in inventory["resources"] if r["kind"] == "filesystem" and r["identity"].get("uuid") == uuid]
        assert len(matches) == 1, matches
        return matches[0]

    fixture = json.loads(remote("cat", tools + "/fault-filesystem.json"))
    workspace = {"resourceId": filesystem("937f5bb8-9827-4809-ba8f-17a605c73175"),
                 "path": "/mnt/quickstart-m07-3d0a/m10-3d0a/fault-workspace-1"}
    repository = {"resourceId": filesystem(fixture["uuid"]), "path": "/mnt/quickstart-m10-3d0a-fault/repo-" + args.case + ("" if args.run_id == "v1" else "-" + args.run_id)}
    draft = {"owner": "system", "sourceId": "c1d2c883530ce96b400eecba", "pointId": point_id,
             "workspace": workspace, "repository": repository, "roots": ["data"], "initialize": True}
    review = request("backups/plans/", draft)
    save("review", review)
    stage = "capabilities" if args.case == "missing" else "backup"
    save("gate-armed", probe("fault-gate-arm-" + stage))
    body = {"plan": review["plan"], "idempotencyKey": key, "confirmation": review["confirmation"], "acknowledged": True}
    task = request("backups/apply/", body)
    assert request("backups/apply/", body)["id"] == task["id"]
    save("accepted", task)
    deadline = time.monotonic() + 180
    gate = None
    while time.monotonic() < deadline:
        result = subprocess.run(ssh + [shlex.join(["cat", tools + "/engine-gate.entered"])], capture_output=True, timeout=10)
        if result.returncode == 0:
            gate = dict(line.split("=", 1) for line in result.stdout.decode().splitlines())
            break
        current = read_task(task["id"])
        if current["state"] not in ("queued", "running"):
            save("task", current)
            raise AssertionError("task ended before injected fault: " + json.dumps({k: current.get(k) for k in ("id", "state", "error")}, ensure_ascii=False))
        time.sleep(1)
    assert gate and gate["stage"] == stage, "real engine did not reach controlled boundary"
    assert re.fullmatch(r"[0-9]+", gate["pid"])
    assert re.fullmatch(r"[0-9]+", gate["startTicks"])
    if stage == "backup":
        assert gate["writer"] == "qs-" + task["id"][:32], "gate belongs to another task"
    save("gate-entered", gate)
    assert_gate_alive(gate, task["id"])
    if args.case == "missing":
        save("injected", probe("fault-unmount"))
    elif args.case == "full":
        save("injected", probe("fault-fill"))
    elif args.case == "view":
        save("injected", probe("fault-view-invalidate"))
    elif args.case == "cancel":
        save("cancel-response", request("backups/cancel/", {"id": task["id"]}))
    elif args.case == "crash":
        # Leave this accepted task at its live leased boundary for the separate
        # controlled crash/reboot probe. Do not kill any process by a guessed ID.
        save("crash-ready", {"task": task["id"], "gate": gate, "submissionKey": key})
        print(json.dumps({"status": "ready-for-controlled-crash", "task": task["id"]}))
        raise SystemExit(0)
    if args.case != "cancel":
        assert_gate_alive(gate, task["id"])
        save("gate-released", probe("fault-gate-release"))

deadline = time.monotonic() + 240
while task["state"] in ("queued", "running") and time.monotonic() < deadline:
    time.sleep(0.5)
    task = read_task(task["id"])
save("task", task)
expected_state = "succeeded" if args.case == "control" else "failed"
assert task["state"] == expected_state, {k: task.get(k) for k in ("id", "state", "error", "response")}
if args.case == "missing":
    save("remounted", probe("fault-remount"))
elif args.case == "full":
    save("fill-removed", probe("fault-clear-fill"))
status = request("backups/")
save("backups-status", status)
job = next((j for j in status["state"]["jobs"] if j["id"] == task["id"]), None)
if args.case == "cancel":
    assert job and job["state"] == "cancelled", job
elif args.case == "control":
    assert job and job["state"] == "succeeded" and job["result"]["repositoryVerified"], job
elif job is not None:
    assert job["state"] == "failed", job
    if args.case == "full":
        assert "BACKUP_REPOSITORY_FULL" in job.get("error", ""), job.get("error")
views = probe("fault-view-status")
save("remaining-views", views)
assert not views["records"], "finally cleanup left a temporary view"
source = probe("system-check")
save("original-data", source)
assert source["sha256Before"] == "edeadec8f638055689d5be63b4bcf2654fb64bf91fb6651e9a924f052a9c7db0", source
recovery = request("recovery/")
save("recovery-after", recovery)
assert any(p["id"] == point_id and p["state"] == "available" for p in recovery["points"])
alerts = probe("fault-attention")
save("attention", alerts)
if args.case not in ("cancel", "control"):
    confirmed = {(r["id"], r["identity"]["key"]) for r in task["plan"]["check"]["resources"] if r["identity"].get("reliable")}
    assert any(e["kind"] == "backup-failed" and e["active"] and (e["binding"]["id"], e["binding"]["identity"]) in confirmed for e in alerts["events"])
same = request("task-by-key/?" + urllib.parse.urlencode({"key": key}))
assert same["task"]["id"] == task["id"] and same["task"]["state"] == expected_state
save("summary", {"status": "passed", "case": args.case, "task": task["id"], "persistentOriginalFailure": args.case != "control",
                 "jobState": None if job is None else job["state"], "viewCleanup": True, "sourceHashPreserved": True,
                 "originalPointAvailable": True, "alertBoundToConfirmedIdentity": args.case not in ("cancel", "control"),
                 "scope": "real Backuprepo CLI and production services, faults only in enrolled 96 MiB loop filesystem or exact owned RO view"})
print(json.dumps({"status": "passed", "case": args.case, "task": task["id"]}))
