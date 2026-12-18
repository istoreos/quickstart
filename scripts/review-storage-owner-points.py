#!/usr/bin/env python3
"""Owner-backed create/restore/clone/delete through production QuickStart routes."""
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
parser.add_argument("--output", required=True)
parser.add_argument("--run-id", default="v4", help="Stable identity for this deliberate qualification run; never auto-increment on failure")
parser.add_argument("--through", choices=("restore", "all"), default="all")
parser.add_argument("--existing-point", help="Diagnose restore of an existing test point without creating another")
args = parser.parse_args()
if not __debug__:
    parser.error("qualification requires Python assertions; do not use -O or PYTHONOPTIMIZE")
if not re.fullmatch(r"[a-z0-9-]{1,32}", args.run_id):
    parser.error("invalid run identity")
out = Path(args.output)
out.mkdir(parents=True, exist_ok=True)
base = "http://127.0.0.1:15189/cgi-bin/luci/istore/storage/v1/"
environment = "01a20529-bd29-7ff0-a52e-2ee036c1812b"
original_point = "01a2060e-a293-7e90-9c0a-e72458d9ace2"
command = ["ssh", "-o", "BatchMode=yes", "root@192.168.30.7"]
marker_path = "/data/quickstart-m10-3d0a-rollback-" + args.run_id


def write_marker(value):
    subprocess.run(command + [shlex.join(["/usr/bin/incus", "exec", "lh-" + environment.replace("-", ""),
                                          "--", "/bin/busybox", "tee", marker_path])],
                   input=value, stdout=subprocess.DEVNULL, check=True, timeout=15)


def save(name, value):
    (out / (name + ".json")).write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n")


def request(path, body=None):
    # Preserve the signed plan's UTF-8 representation as JSON.stringify does.
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode()
    req = urllib.request.Request(base + path, data, {"Content-Type": "application/json", "X-Quickstart-Storage-Lab": "3d0a"})
    response = json.load(urllib.request.urlopen(req, timeout=100))
    assert response.get("success") == 0, response
    return response["result"]


def execute(action, point_id="", name="", before_submit=None):
    key = "m10-3d0a-api-owner-" + action + "-" + args.run_id
    lookup = request("task-by-key/?" + urllib.parse.urlencode({"key": key}))
    if lookup["state"] == "found":
        task = lookup["task"]
    else:
        if before_submit is not None:
            before_submit()
        review = request("recovery/plans/", {"owner": "lighthost", "sourceId": environment, "pointId": point_id, "action": action, "name": name})
        save(action + "-review", review)
        body = {"plan": review["plan"], "idempotencyKey": key, "confirmation": review["confirmation"], "acknowledged": True}
        task = request("recovery/apply/", body)
        assert request("recovery/apply/", body)["id"] == task["id"]
    deadline = time.monotonic() + 300
    while task["state"] in ("queued", "running") and time.monotonic() < deadline:
        time.sleep(1)
        task = request("task/?id=" + task["id"])
    save(action + "-task", task)
    assert task["state"] == "succeeded", {k: task.get(k) for k in ("id", "state", "error", "response")}
    return task


before = request("recovery/")
assert any(p["id"] == original_point and p["state"] == "available" for p in before["points"])
point_name = "QuickStart M10 API lifecycle " + args.run_id
if args.existing_point:
    assert args.through == "restore", "existing-point diagnosis stops after restore"
    points = before["points"]
    matches = [p for p in points if p["owner"] == "lighthost" and p["sourceId"] == environment and p["id"] == args.existing_point]
else:
    created = execute("create", name=point_name, before_submit=lambda: write_marker(b"snapshot-original\n"))
    points = created["response"]["points"]
    matches = [p for p in points if p["owner"] == "lighthost" and p["sourceId"] == environment and p["name"] == point_name]
assert len(matches) == 1 and matches[0]["state"] == "available", matches
point_id = matches[0]["id"]
assert point_id != original_point
execute("restore", point_id, before_submit=None if args.existing_point else lambda: write_marker(b"changed-after-snapshot\n"))
if not args.existing_point:
    value = subprocess.check_output(command + [shlex.join(["/usr/bin/incus", "file", "pull", "lh-" + environment.replace("-", "") + marker_path, "-"])], timeout=15)
    assert value == b"snapshot-original\n", "owner restore did not restore the pre-change file"
if args.through == "restore":
    save("restore-summary", {"status": "owner-restore-succeeded", "point": point_id, "runId": args.run_id})
    print(json.dumps({"status": "owner-restore-succeeded", "point": point_id}))
    raise SystemExit(0)
clone_name = "QuickStart M10 API clone " + args.run_id
execute("clone", point_id, clone_name)

owner = json.loads(subprocess.check_output(command + ["/etc/quickstart/storage/m10-3d0a-tools/quickstart-storage-protection-lab owner-list"], timeout=90))
save("owner-after-clone", owner)
clones = [e for e in owner["environments"] if e["displayName"] == clone_name and e["id"] != environment]
assert len(clones) == 1 and clones[0]["actualState"] == "running", clones
clone_id = clones[0]["id"]
assert re.fullmatch(r"[0-9a-f-]{36}", clone_id)
for environment_id in (environment, clone_id):
    instance = "lh-" + environment_id.replace("-", "")
    mount = "/mnt/quickstart-m07-3d0a/lighthost/state/storage-pools/qs_host_8912884757e627c3/containers/" + instance
    subprocess.run(command + ["mountpoint -q " + shlex.quote(mount) + " && test ! -L " + shlex.quote(mount)], check=True, timeout=10)
    def read_file(path):
        return subprocess.check_output(command + [shlex.join(["timeout", "8", "/usr/bin/incus", "file", "pull", instance + path, "-"])], timeout=15)
    value = read_file("/data/volume-sentinel")
    assert value == b"quickstart-m06-3d0a-container-retained\n", environment_id
    value = read_file("/root-sentinel")
    assert value == b"quickstart-m06-3d0a-container-retained\n", environment_id
    value = read_file(marker_path)
    assert value == b"snapshot-original\n", environment_id
    heartbeat = read_file("/data/heartbeat")
    time.sleep(1.1)
    assert read_file("/data/heartbeat") != heartbeat, environment_id
execute("delete", point_id)
after = request("recovery/")
assert not any(p["id"] == point_id and p["state"] == "available" for p in after["points"])
assert any(p["id"] == original_point and p["state"] == "available" for p in after["points"])
save("recovery-after", after)
save("summary", {"status": "passed", "sourceEnvironment": environment, "point": point_id, "independentClone": clone_id,
                 "sourceAndCloneRunningWithOriginalSentinel": True, "pointCreatedRestoredClonedDeleted": True,
                 "postSnapshotChangeReverted": True, "sourceAndCloneHeartbeatAdvancing": True, "hostMountPathsPreserved": True,
                 "originalPointPreserved": True, "scope": "actual owner API; Incus used only for bounded readback, no direct LV writes"})
print(json.dumps({"status": "passed", "point": point_id, "clone": clone_id}))
