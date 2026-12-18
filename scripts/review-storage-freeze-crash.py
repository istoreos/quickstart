#!/usr/bin/env python3
"""Exact enrolled M10 origin only; kill worker, prove independent guard cleanup."""
import hashlib
import json
import shlex
import subprocess
import time
from pathlib import Path

if not __debug__:
    raise SystemExit("qualification requires assertions")
out = Path("docs/archive/evidence/storage-production/M10/freeze/crash-v2")
out.mkdir(parents=True, exist_ok=True)
tools = "/etc/quickstart/storage/m10-3d0a-tools"
binary = tools + "/quickstart-storage-protection-lab-freeze-v2"
mode = "system-online-fault-crash-v2"
task_id = hashlib.sha256(json.dumps("m10-3d0a-system-freeze-crash-v2").encode()).hexdigest()


def remote(*args):
    return subprocess.check_output(["ssh", "root@192.168.30.7", shlex.join(args)], timeout=20)


def save(name, value):
    (out / (name + ".json")).write_text(json.dumps(value, indent=2) + "\n")


def stat(pid):
    return remote("cat", "/proc/" + pid + "/stat").decode().rsplit(") ", 1)[1].split()


def command(pid):
    return remote("cat", "/proc/" + pid + "/cmdline").decode().split("\0")[:2]


def suspended(uuid):
    return remote("sh", "-c", 'for d in /sys/class/block/dm-*/dm; do '
                  'if [ "$(cat "$d/uuid")" = ' + shlex.quote(uuid) +
                  ' ]; then cat "$d/suspended"; fi; done').decode().strip()


# A previous accepted task is evidence, never permission to execute again.
remote("test", "!", "-e", "/etc/quickstart/storage/tasks/" + task_id + ".json")
remote("test", "!", "-e", tools + "/freeze-crash-v1.entered")
previous = dict(line.split("=", 1) for line in remote("cat", tools + "/freeze-fault.entered").decode().splitlines())
assert previous["mode"] == "crash"
remote("test", "!", "-e", "/proc/" + previous["pid"])
remote("mv", tools + "/freeze-fault.entered", tools + "/freeze-crash-v1.entered")
launch = ('echo $$ > ' + tools + '/freeze-worker.pid; exec env '
          'PATH=' + tools + '/freeze-fault-bin:/usr/sbin:/usr/bin:/sbin:/bin '
          + binary + ' ' + mode + ' > ' + tools + '/freeze-crash-v2.stdout 2> '
          + tools + '/freeze-crash-v2.stderr')
worker = subprocess.Popen(["ssh", "root@192.168.30.7", launch])
deadline = time.monotonic() + 120
while time.monotonic() < deadline:
    result = subprocess.run(["ssh", "root@192.168.30.7", "cat " + tools + "/freeze-fault.entered"], capture_output=True, timeout=10)
    if result.returncode == 0:
        marker = dict(line.split("=", 1) for line in result.stdout.decode().splitlines())
        assert marker["mode"] == "crash"
        break
    if worker.poll() is not None:
        raise RuntimeError("worker exited before injection; inspect original record")
    time.sleep(0.2)
else:
    raise RuntimeError("injection deadline exceeded; do not replay")
save("injected", marker)
pid = remote("cat", tools + "/freeze-worker.pid").decode().strip()
assert pid.isdecimal() and command(pid) == [binary, mode]
ticks = stat(pid)[19]
guards = []
# Some OpenWrt kernels omit /proc/PID/task/PID/children. Use actual PPID.
for row in remote("ps", "w").decode().splitlines():
    if "/usr/libexec/quickstart-storage-guard recovery-lvm-snapshot" not in row:
        continue
    candidate = row.split()[0]
    if command(candidate) == ["/usr/libexec/quickstart-storage-guard", "recovery-lvm-snapshot"] and stat(candidate)[1] == pid:
        guards.append(candidate)
assert len(guards) == 1, guards
guard = guards[0]
records = json.loads(remote("cat", "/etc/quickstart/storage/system-points.json"))["records"]
point = next(p for p in records if p.get("taskKey") == "qs-point-" + task_id)
save("held-point", point)
assert point["freezeState"] == "held" and suspended(marker["uuid"]) == "1"
remote("sh", "-c", 'test "$(awk \'{print $22}\' /proc/' + pid + '/stat)" = ' + ticks + ' && kill -KILL ' + pid)
assert command(guard) == ["/usr/libexec/quickstart-storage-guard", "recovery-lvm-snapshot"]
locked = subprocess.run(["ssh", "root@192.168.30.7", "flock -n /etc/quickstart/storage/tasks/writer.lock true"], capture_output=True, timeout=10)
assert locked.returncode == 1
save("guard-survived-worker", {"workerPID": pid, "guardPID": guard, "hostLeaseRetained": True})
deadline = time.monotonic() + 45
while time.monotonic() < deadline:
    value = suspended(marker["uuid"])
    if value == "0":
        break
    assert value == "1", value
    time.sleep(1)
else:
    raise RuntimeError("independent guard failed to resume within deadline")
worker.wait(timeout=10)
records = json.loads(remote("cat", "/etc/quickstart/storage/system-points.json"))["records"]
point = next(p for p in records if p.get("taskKey") == "qs-point-" + task_id)
save("orphan-before-boot", point)
assert point["freezeState"] == "held" and not point.get("snapshotUuid")
save("summary", {"status": "passed-awaiting-boot-reconciliation", "task": task_id,
                 "workerKilledAfterExactIdentityCheck": True, "guardRetainedHostLease": True,
                 "originalDMSuspended": "0", "resumeByIndependentGuard": True,
                 "pointJournalPreserved": True, "snapshotNotClaimed": True})
print("PASS independent guard survived worker crash and resumed exact DM; boot reconciliation pending")
