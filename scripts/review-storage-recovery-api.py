#!/usr/bin/env python3
"""Actual M10 VM API lifecycle. The loopback server enforces fixture scope."""
import argparse
import json
import time
import subprocess
import shlex
import urllib.parse
import urllib.request
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument("--output", required=True)
parser.add_argument("--source", choices=("system", "lighthost", "vm"), required=True)
parser.add_argument("--pause-backup", action="store_true")
parser.add_argument("--run-id", choices=("v1","v2","v3"),default="v1")
args = parser.parse_args()
if not __debug__: parser.error("qualification requires assertions")
out = Path(args.output)
out.mkdir(parents=True, exist_ok=True)
base = "http://127.0.0.1:15189/cgi-bin/luci/istore/storage/v1/"


def request(path, body=None, read_only=False):
    headers = {"Content-Type": "application/json", "X-Quickstart-Storage-Lab": "3d0a"}
    if read_only:
        headers["X-Storage-Lab-Read-Only"] = "1"
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode()
    response = json.load(urllib.request.urlopen(urllib.request.Request(base + path, data, headers), timeout=100))
    return response


def result(path, body=None):
    response = request(path, body)
    assert response.get("success") == 0, response
    return response["result"]


def save(name, value):
    (out / (name + ".json")).write_text(json.dumps(value, ensure_ascii=False, indent=2) + "\n")


def execute(kind, draft, key):
    previous = result("task-by-key/?" + urllib.parse.urlencode({"key": key}))
    if previous["state"] == "found":
        task = previous["task"]
    else:
        review = result(kind + "plans/", draft)
        save(kind.replace("/", "-") + "review", review)
        denied = request(kind + "apply/", {"plan": review["plan"], "idempotencyKey": key,
                                           "confirmation": review["confirmation"], "acknowledged": True}, True)
        assert denied.get("success") != 0, "read-only session executed a storage operation"
        body = {"plan": review["plan"], "idempotencyKey": key,
                "confirmation": review["confirmation"], "acknowledged": True}
        if args.source=="vm" and args.pause_backup and kind=="backups/":
            save("gate-armed",probe("fault-gate-arm-backup"))
        task = result(kind + "apply/", body)
        repeated = result(kind + "apply/", body)
        assert repeated["id"] == task["id"], "same submission created another task"
    checked=False
    deadline = time.monotonic() + 240
    while task["state"] in ("queued", "running") and time.monotonic() < deadline:
        if args.source=="vm" and args.pause_backup and kind=="backups/" and not checked:
            boundary=subprocess.run(["ssh","root@192.168.30.7","cat /etc/quickstart/storage/m10-3d0a-tools/engine-gate.entered"],capture_output=True,timeout=10)
            if boundary.returncode==0:
                gate=dict(line.split("=",1) for line in boundary.stdout.decode().splitlines())
                if gate.get("writer")=="qs-"+task["id"][:32]:
                    save("gate-entered",gate);save("readonly-view-proof",probe("vm-view-proof"));save("gate-released",probe("fault-gate-release"));checked=True
        time.sleep(0.5)
        task = result("task/?" + urllib.parse.urlencode({"id": task["id"]}))
    save(kind.replace("/", "-") + "task", task)
    assert task["state"] == "succeeded", {k:task.get(k) for k in ("id","state","error","response")}
    return task


def probe(mode):
    return json.loads(subprocess.check_output(["ssh","root@192.168.30.7",shlex.join(["/etc/quickstart/storage/m10-3d0a-tools/quickstart-storage-protection-lab-guest-final",mode])],timeout=100))

inventory = result("inventory/")
recovery = result("recovery/")
assert not recovery["partial"], recovery
source_id = "c1d2c883530ce96b400eecba" if args.source == "system" else "01a20529-bd29-7ff0-a52e-2ee036c1812b"
point_id = "5141ee41aa0acafb1515f42e95f0c574" if args.source == "system" else "01a2060e-a293-7e90-9c0a-e72458d9ace2"
source_owner=args.source
if args.source=="vm":
    manifest=json.loads(subprocess.check_output(["ssh","root@192.168.30.7","cat /etc/quickstart/storage/m10-3d0a-tools/vm-environment.json"]))
    source_id=manifest["environment"];source_owner="lighthost"
    execute("recovery/",{"owner":source_owner,"sourceId":source_id,"action":"create","name":"QuickStart M10 single GPT EXT4 snapshot"},"m10-3d0a-vm-point-v1")
    recovery=result("recovery/")
    matches=[p for p in recovery["points"] if p["sourceId"]==source_id and p["name"]=="QuickStart M10 single GPT EXT4 snapshot"]
    assert len(matches)==1;point_id=matches[0]["id"]
    save("vm-recovery",recovery)
assert any(p["id"] == point_id and p["state"] == "available" for p in recovery["points"])


def filesystem(uuid):
    matches = [r for r in inventory["resources"] if r["kind"] == "filesystem" and r["identity"].get("uuid") == uuid]
    assert len(matches) == 1, matches
    return matches[0]["id"]


workspace_fs = filesystem("937f5bb8-9827-4809-ba8f-17a605c73175")
repo_fs = filesystem("f05c7de2-c49c-4d64-8400-1c7a67a2553b")
workspace = {"resourceId": workspace_fs, "path": "/mnt/quickstart-m07-3d0a/m10-3d0a/api-workspace-1"}
repo = {"resourceId": repo_fs, "path": "/mnt/m05-3d0a-purpose-free-4k/m10-3d0a-api-repo-" + args.source + "-1"}
destination = {"resourceId": workspace_fs, "path": "/mnt/quickstart-m07-3d0a/m10-3d0a/api-restore-" + args.source + "-1"}
if args.source=="vm":
    suffix="-1" if args.run_id=="v1" else "-"+args.run_id
    repo["path"]="/mnt/m05-3d0a-purpose-free-4k/m10-3d0a-api-repo-vm"+suffix
    destination["path"]="/mnt/quickstart-m07-3d0a/m10-3d0a/api-restore-vm"+suffix
    for directory in [repo["path"],destination["path"]]:
        subprocess.run(["ssh","root@192.168.30.7",shlex.join(["mkdir","-p","-m","700",directory])],check=True)
backup = execute("backups/", {"owner": source_owner, "sourceId": source_id, "pointId": point_id,
                              "workspace": workspace, "repository": repo, "roots": ["data"] if args.source in ("system","vm") else ["data", "sbin"], "initialize": True},
                 "m10-3d0a-api-backup-" + args.source + "-"+args.run_id)
status = result("backups/")
job = next(j for j in status["state"]["jobs"] if j["id"] == backup["id"])
assert job["state"] == "succeeded" and job["result"]["repositoryVerified"], job
restore = execute("backups/restore/", {"backupId": backup["id"], "destination": destination},
                  "m10-3d0a-api-restore-" + args.source + "-"+args.run_id)
status = result("backups/")
restored = next(j for j in status["state"]["restores"] if j["id"] == restore["id"])
assert restored["proof"]["method"] == "independent-readback-blake3-256", restored
after = result("recovery/")
assert any(p["id"] == point_id and p["state"] == "available" for p in after["points"]), "original point was damaged"
save("status", status)
save("recovery-after", after)
save("summary", {"status": "passed", "source": args.source, "backupTask": backup["id"], "restoreTask": restore["id"],
                 "sameSubmissionReturnsOriginalTask": True, "readOnlyApplyRejected": True, "originalPointAvailable": True,
                 "fileProof": restored["proof"], "scope": "actual VM production routes/services with isolated login and fixture scope; application runtime checked separately"})
print(json.dumps({"status": "passed", "source": args.source, "fileProof": restored["proof"]}, ensure_ascii=False))
