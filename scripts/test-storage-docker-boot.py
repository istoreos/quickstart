#!/usr/bin/env python3
"""Explicit VM-only Docker boot cases. Does not format disks or copy data."""
raise SystemExit("RETIRED: 此历史测试依赖已移除的第三方 init 守卫，不能证明原生启动缺盘保护。不得继续自动重启或注入故障；需另行确认原生保护方案。")

import argparse
import hashlib
import json
import pathlib
import subprocess
import time

parser = argparse.ArgumentParser()
parser.add_argument("--case", required=True, choices=["normal", "missing", "delayed", "wrong-uuid", "readonly", "overlay-empty"])
parser.add_argument("--output", required=True)
args = parser.parse_args()
out = pathlib.Path(args.output)
out.mkdir(parents=True, exist_ok=False)
remote = "root@192.168.30.7"
lab = "/etc/quickstart/storage/m06-3d0a-tools/quickstart-storage-docker-lab"


def ssh(command, data=None, timeout=45, check=True):
    result = subprocess.run(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=4", remote, command], input=data, capture_output=True, timeout=timeout)
    if check and result.returncode:
        raise RuntimeError(result.stderr.decode(errors="replace"))
    return result


def inspection(name):
    result = ssh(lab + " inspect")
    (out / (name + ".json")).write_bytes(result.stdout)
    (out / (name + ".stderr")).write_bytes(result.stderr)
    return json.loads(result.stdout)["result"]


def unchanged_files():
    return ssh("sha256sum /etc/quickstart/storage/docker.json /etc/quickstart/storage/system-volumes.json /etc/config/dockerd /etc/config/fstab /etc/config/mdadm /etc/lvm/lvm.conf /etc/quickstart/storage/docker-lab-tasks-3d0a/*.json").stdout.decode()


before = inspection("before")
assert before["status"]["ready"], "begin each case with the real original mount and Docker ready"
target = before["status"]["handoff"]["parameters"]["target"]
assert target["uuid"] == "e9be945c-7a07-47d0-a1d5-b05d71f3161d"
assert target["path"].split("/")[-1] in ("docker verified O'Brien $literal", "docker final O'Brien $literal")
old_boot = ssh("cat /proc/sys/kernel/random/boot_id").stdout.decode().strip()
hashes = unchanged_files()
(out / "before-hashes.txt").write_text(hashes)
ssh("cat > /etc/quickstart/storage/m06-3d0a-tools/boot-mode", (args.case + "\n").encode())
print("Rebooting dedicated VM for " + args.case, flush=True)
ssh("reboot", timeout=10, check=False)
deadline = time.monotonic() + 180
new_boot = ""
while time.monotonic() < deadline:
    time.sleep(2)
    try:
        probe = ssh("cat /proc/sys/kernel/random/boot_id", timeout=8, check=False)
        value = probe.stdout.decode().strip()
        if probe.returncode == 0 and value and value != old_boot:
            new_boot = value
            break
    except subprocess.TimeoutExpired:
        pass
assert new_boot, "VM did not return with a new boot ID"
print("VM returned; waiting for native dockerd startup decision", flush=True)
after = None
while time.monotonic() < deadline:
    # Wait until rc scripts have passed S99 and the bounded guard can finish.
    uptime = float(ssh("cat /proc/uptime").stdout.split()[0])
    if uptime < 60:
        time.sleep(3)
        continue
    after = inspection("after")
    if args.case in ("normal", "delayed") and not after["status"]["ready"]:
        time.sleep(3)
        continue
    break
assert after is not None
expected = args.case in ("normal", "delayed")
status = after["status"]
assert status["ready"] is expected, status["reason"]
assert bool(status["runtime"] and status["runtime"]["running"]) is expected
assert status["handoff"]["phase"] == "active"
assert unchanged_files() == hashes, "boot changed app/ownership/config/task records; possible replay"
(out / "after-hashes.txt").write_text(unchanged_files())
for name in ["restore.stdout", "restore.stderr", "inject.stdout", "inject.stderr"]:
    (out / name).write_bytes(ssh("cat /etc/quickstart/storage/m06-3d0a-tools/" + name, check=False).stdout)
restored = json.loads((out / "restore.stdout").read_text())
injected = json.loads((out / "inject.stdout").read_text())
assert restored["error"] == "" and injected["error"] == "", (restored.get("error"), injected.get("error"))
assert restored["result"]["mode"] == args.case and injected["result"]["mode"] == args.case
assert len(restored["result"]["devices"]) == (31 if args.case in ("missing", "delayed") else 32)
if args.case == "wrong-uuid":
    assert injected["result"]["overmounted"] and injected["result"]["actualDevice"] != injected["result"]["expectedDevice"]
if args.case == "readonly":
    assert injected["result"]["mountedReadonly"]
    assert any(r["id"] == target["resourceId"] and r["readOnly"] for r in after["inventory"]["resources"])
if args.case == "overlay-empty":
    assert injected["result"]["overlayOnlyEmptyDirectory"]
if args.case == "missing":
    assert not any(r["kind"] == "filesystem" and r["identity"].get("uuid") == target["uuid"] for r in after["inventory"]["resources"])
(out / "guard-log.txt").write_bytes(ssh("logread -e quickstart-storage-guard", check=False).stdout)
if expected:
    metadata = ssh(lab + " verify-metadata")
    (out / "metadata.json").write_bytes(metadata.stdout)
    assert json.loads(metadata.stdout)["error"] == ""
    assert status["runtime"]["containerIds"] == before["status"]["runtime"]["containerIds"]
if args.case == "delayed":
    arrival = ssh("cat /etc/quickstart/storage/m06-3d0a-tools/delayed-result.json").stdout
    (out / "delayed-result.json").write_bytes(arrival)
    assert json.loads(arrival)["guardWasWaitingBeforeArrival"]
if args.case == "overlay-empty":
    assert not ssh("find /etc/quickstart/storage/m06-3d0a-tools/empty-overlay -type f").stdout.strip(), "Docker wrote into overlay fallback"
result = {"status": "passed", "case": args.case, "bootBefore": old_boot, "bootAfter": new_boot, "dockerStarted": expected, "sameContainerIDs": expected, "sameConfigOwnershipAndTerminalTasks": True, "expectedUUID": target["uuid"], "guardReason": status["reason"], "scope": "real VM reboot; enrollment-only storage arrival/failure fixtures, production guard and native Docker init; no physical hardware claim"}
(out / "summary.json").write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n")
print(json.dumps(result, ensure_ascii=False), flush=True)
