#!/usr/bin/env python3
"""Exercise the installed Quickstart editor on one disposable iStoreOS 25 loop image."""

import argparse
import importlib.util
import json
from pathlib import Path
import re
import secrets
import time


helper = Path(__file__).with_name("storage-filesystem-smoke.py")
spec = importlib.util.spec_from_file_location("storage_smoke", helper)
smoke = importlib.util.module_from_spec(spec)
spec.loader.exec_module(smoke)

base = "/etc/quickstart/storage/test-disks"
image = base + "/quickstart-retirement-i25-r1.img"
mountpoint = "/mnt/qs-retirement-i25-r1"


def check(condition, message):
    if not condition:
        raise smoke.SmokeError(message)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--destructive", action="store_true")
    args = parser.parse_args()
    check(args.destructive, "explicit --destructive required for disposable image")
    remote = smoke.Remote("root@192.168.9.211")
    check("iStoreOS" in remote.run(["cat", "/etc/openwrt_release"]), "unexpected device")
    check(remote.run(["findmnt", "-n", "-o", "SOURCE", "-T", "/overlay"]).strip() == "/dev/nvme0n1p3", "overlay changed")
    remote.run(["test", "!", "-e", base])
    remote.run(["test", "!", "-e", "/etc/quickstart/storage/test-disks.json"])
    remote.run(["test", "!", "-e", image])
    remote.run(["test", "!", "-e", mountpoint])
    remote.run(["mkdir", "-m", "0700", base])
    remote.run(["dd", "if=/dev/zero", "of=" + image, "bs=1M", "count=0", "seek=512"])
    remote.run(["/tmp/storage-lab-enroll"])
    loop = remote.run(["losetup", "-f", "--show", "-P", image]).strip()
    check(re.fullmatch(r"/dev/loop[0-9]+", loop) is not None, "unexpected loop path")
    check(loop in remote.run(["losetup", "-j", image]), "loop backing changed")
    api = None
    created = False
    try:
        api = smoke.QuickStartAPI(remote)
        snapshot = smoke.inventory(api, True)
        disk = next((r for r in snapshot["resources"] if r.get("kind") == "disk" and r.get("currentPath") == loop), None)
        check(disk is not None and not disk.get("protected") and not disk.get("readOnly") and not disk.get("partitionTable"), "loop is not an empty editable disk")
        check(not any(disk["id"] in r.get("parents", []) for r in snapshot["resources"] if r.get("kind") == "partition"), "loop has partitions")
        sector = int(disk["details"]["logicalSectorBytes"])
        check(sector in (512, 4096), "unexpected logical sector size")
        inspected = api.request("POST", "/cgi-bin/luci/istore/storage/v1/editor/inspect/", {"diskId": disk["id"]})
        check(isinstance(inspected.get("ready"), dict) and not inspected.get("unmount"), "editor preflight blocked")
        draft = {"id": secrets.token_hex(16), "kind": "create", "startSector": str(4 * 1048576 // sector),
                 "bytes": "134217728", "alignmentMiB": 4, "noMount": True}
        preview = api.request("POST", "/cgi-bin/luci/istore/storage/v1/editor/plans/",
                              {"ready": inspected["ready"], "operations": [draft]})
        check(len(preview["operations"]) == 1 and preview["operations"][0]["noMount"], "create plan changed")
        created = True
        create_task = smoke.apply_preview(api, "/cgi-bin/luci/istore/storage/v1/layout/apply/", preview, "retire-create-")
        snapshot = smoke.inventory(api, True)
        part = next((r for r in snapshot["resources"] if r.get("kind") == "partition" and disk["id"] in r.get("parents", [])), None)
        check(part is not None and part["currentPath"] == loop + "p1", "partition missing")
        filesystem = next((r for r in snapshot["resources"] if r.get("kind") == "filesystem" and part["id"] in r.get("parents", [])), None)
        check(filesystem is not None and filesystem.get("filesystem") == "ext4" and filesystem["identity"]["uuid"] == preview["operations"][0]["fsUUID"], "filesystem identity changed")
        check(not filesystem.get("mounts"), "format-only partition mounted unexpectedly")
        remote.run(["mkdir", mountpoint])
        try:
            remote.run(["mount", "-t", "ext4", part["currentPath"], mountpoint])
            remote.run(["test", "-d", mountpoint + "/lost+found"])
            remote.run(["umount", mountpoint])
        finally:
            remote.run(["rmdir", mountpoint])
        inspected = api.request("POST", "/cgi-bin/luci/istore/storage/v1/editor/inspect/", {"diskId": disk["id"]})
        check(isinstance(inspected.get("ready"), dict), "delete preflight blocked")
        preview = api.request("POST", "/cgi-bin/luci/istore/storage/v1/editor/plans/",
                              {"ready": inspected["ready"], "operations": [{"id": secrets.token_hex(16), "kind": "delete", "resourceId": part["id"]}]})
        delete_task = smoke.apply_preview(api, "/cgi-bin/luci/istore/storage/v1/layout/apply/", preview, "retire-delete-")
        for _ in range(20):
            snapshot = smoke.inventory(api, True)
            if not any(r.get("kind") == "partition" and disk["id"] in r.get("parents", []) for r in snapshot["resources"]):
                break
            time.sleep(1)
        check(not any(r.get("kind") == "partition" and disk["id"] in r.get("parents", []) for r in snapshot["resources"]), "test partition remains")
        section = "quickstart_storage_" + filesystem["identity"]["uuid"].replace("-", "")
        check(remote.run(["uci", "-q", "get", "fstab." + section + ".uuid"]).strip() == filesystem["identity"]["uuid"], "test fstab UUID changed")
        check(remote.run(["uci", "-q", "get", "fstab." + section + ".enabled"]).strip() == "0", "test fstab still enabled")
        remote.run(["uci", "-q", "delete", "fstab." + section])
        remote.run(["uci", "-q", "commit", "fstab"])
        remote.run(["test", "!", "-e", "/run/quickstart/hotplug-mask.json"])
        check(" /etc/hotplug.d/block " not in remote.run(["cat", "/proc/1/mountinfo"]), "tmpfs mask remains")
        print(json.dumps({"status": "passed", "device": loop, "createTask": create_task, "deleteTask": delete_task,
                          "filesystemUUID": filesystem["identity"]["uuid"]}))
        created = False
    finally:
        if api is not None:
            api.close()
        if not created:
            remote.run(["losetup", "-d", loop])
            remote.run(["rm", image])
            remote.run(["rm", "/etc/quickstart/storage/test-disks.json"])
            remote.run(["rmdir", base])


if __name__ == "__main__":
    main()
