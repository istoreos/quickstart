#!/usr/bin/env python3
"""Exercise the legacy ordinary EXT4 plan on an enrolled disposable loop disk."""

import importlib.util
import json
from pathlib import Path
import re

helper = Path(__file__).with_name("storage-filesystem-smoke.py")
spec = importlib.util.spec_from_file_location("storage_smoke", helper)
smoke = importlib.util.module_from_spec(spec)
spec.loader.exec_module(smoke)

base = "/etc/quickstart/storage/test-disks"
image = base + "/quickstart-retirement-i25-r1.img"
mountpoint = "/mnt/qs-ordinary-i25-r7"


def check(ok, message):
    if not ok:
        raise smoke.SmokeError(message)


def main():
    remote = smoke.Remote("root@192.168.9.211")
    check("iStoreOS" in remote.run(["cat", "/etc/openwrt_release"]), "wrong device")
    check(remote.run(["findmnt", "-n", "-o", "SOURCE", "-T", "/overlay"]).strip() == "/dev/nvme0n1p3", "overlay changed")
    for path in (base, "/etc/quickstart/storage/test-disks.json", image, mountpoint):
        remote.run(["test", "!", "-e", path])
    remote.run(["mkdir", "-m", "0700", base])
    remote.run(["dd", "if=/dev/zero", "of=" + image, "bs=1M", "count=0", "seek=512"])
    remote.run(["/tmp/storage-test-enroll-i25", "ordinary"])
    loop = remote.run(["losetup", "-f", "--show", "-P", image]).strip()
    check(re.fullmatch(r"/dev/loop[0-9]+", loop) is not None, "unexpected loop")
    api = smoke.QuickStartAPI(remote)
    success = False
    try:
        snapshot = smoke.inventory(api, True)
        disk = next((r for r in snapshot["resources"] if r.get("kind") == "disk" and r.get("currentPath") == loop), None)
        check(disk is not None and not disk.get("protected") and not disk.get("partitionTable"), "disposable source unavailable")
        preview = api.request("POST", "/cgi-bin/luci/istore/storage/v1/plans/", {"operations": [
            {"kind": "prepare-ext4-disk", "resourceId": disk["id"], "mountPoint": mountpoint}
        ]})
        check(preview["plan"]["request"]["action"] == "ordinary-ext4", "wrong route")
        task = smoke.apply_preview(api, "/cgi-bin/luci/istore/storage/v1/plans/apply/", preview, "ordinary-mask-r7-")
        snapshot = smoke.inventory(api, True)
        part = next((r for r in snapshot["resources"] if r.get("kind") == "partition" and disk["id"] in r.get("parents", [])), None)
        check(part is not None and part["currentPath"] == loop + "p1", "partition missing")
        fs = next((r for r in snapshot["resources"] if r.get("kind") == "filesystem" and part["id"] in r.get("parents", [])), None)
        check(fs is not None and fs.get("filesystem") == "ext4" and mountpoint in fs.get("mounts", []), "filesystem handoff missing")
        check(" /etc/hotplug.d/block " not in remote.run(["cat", "/proc/1/mountinfo"]), "mask remains")
        remote.run(["test", "!", "-e", "/run/quickstart/hotplug-mask.json"])
        uuid = fs["identity"]["uuid"]
        success = True
    finally:
        api.close()
        if success:
            remote.run(["umount", mountpoint])
            remote.run(["rmdir", mountpoint])
            section = "quickstart_storage_" + uuid.replace("-", "").lower()
            check(remote.run(["uci", "-q", "get", "fstab." + section + ".uuid"]).strip() == uuid, "fstab UUID changed")
            check(remote.run(["uci", "-q", "get", "fstab." + section + ".target"]).strip() == mountpoint, "fstab target changed")
            remote.run(["uci", "-q", "delete", "fstab." + section])
            remote.run(["uci", "commit", "fstab"])
            remote.run(["losetup", "-d", loop])
            remote.run(["rm", image])
            remote.run(["rm", "/etc/quickstart/storage/test-disks.json"])
            remote.run(["rmdir", base])
    if success:
        print(json.dumps({"status": "passed", "route": "ordinary-ext4", "task": task, "device": loop, "uuid": uuid}))


if __name__ == "__main__":
    main()
