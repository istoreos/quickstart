#!/usr/bin/env python3
"""Exercise an owned LVM pool and formatted volume on one disposable loop image."""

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
plans = "/cgi-bin/luci/istore/storage/v1/lvm/plans/"
apply = "/cgi-bin/luci/istore/storage/v1/layout/apply/"


def check(ok, message):
    if not ok:
        raise smoke.SmokeError(message)


def plan(api, kind, resource, **fields):
    preview = api.request("POST", plans, {"operations": [{"kind": kind, "resourceId": resource, **fields}]})
    check(preview["plan"]["request"]["action"] == "system-lvm", "wrong plan")
    return preview


def run(api, preview, label):
    return smoke.apply_preview(api, apply, preview, "lvm-mask-r7-" + label + "-")


def current(api, kind, parent):
    snapshot = smoke.inventory(api, True)
    return next((r for r in snapshot["resources"] if r.get("kind") == kind and parent in r.get("parents", [])), None)


def main():
    remote = smoke.Remote("root@192.168.9.211")
    check("iStoreOS" in remote.run(["cat", "/etc/openwrt_release"]), "wrong device")
    check(remote.run(["findmnt", "-n", "-o", "SOURCE", "-T", "/overlay"]).strip() == "/dev/nvme0n1p3", "overlay changed")
    before_vgs = remote.run(["vgs", "--noheadings", "-o", "vg_uuid,lv_count"])
    for path in (base, "/etc/quickstart/storage/test-disks.json", image):
        remote.run(["test", "!", "-e", path])
    remote.run(["mkdir", "-m", "0700", base])
    remote.run(["dd", "if=/dev/zero", "of=" + image, "bs=1M", "count=0", "seek=1024"])
    remote.run(["/tmp/storage-test-enroll-i25", "lvm"])
    loop = remote.run(["losetup", "-f", "--show", "-P", image]).strip()
    check(re.fullmatch(r"/dev/loop[0-9]+", loop) is not None, "unexpected loop")
    api = smoke.QuickStartAPI(remote)
    success = False
    try:
        snapshot = smoke.inventory(api, True)
        disk = next((r for r in snapshot["resources"] if r.get("kind") == "disk" and r.get("currentPath") == loop), None)
        check(disk is not None and not disk.get("protected") and not disk.get("partitionTable"), "disposable source unavailable")
        pool_task = run(api, plan(api, "create-system-pool", disk["id"]), "pool")
        vg = current(api, "vg", disk["id"])
        check(vg is not None and vg.get("owner") == "system", "pool VG missing")
        thin = current(api, "thin-pool", vg["id"])
        check(thin is not None, "thin pool missing")
        volume_task = run(api, plan(api, "create-system-volume", thin["id"], purpose="generic", name="测试卷", bytes="67108864", initialization="format"), "volume")
        lv = current(api, "lv", thin["id"])
        check(lv is not None, "formatted LV missing")
        fs = current(api, "filesystem", lv["id"])
        check(fs is not None and fs.get("filesystem") == "ext4", "formatted filesystem missing")
        remote.run(["test", "!", "-e", "/run/quickstart/hotplug-mask.json"])
        check(" /etc/hotplug.d/block " not in remote.run(["cat", "/proc/1/mountinfo"]), "mask remains")
        delete_volume_task = run(api, plan(api, "delete-system-volume", lv["id"]), "delete-volume")
        delete_pool_task = run(api, plan(api, "delete-system-pool", thin["id"]), "delete-pool")
        check(remote.run(["vgs", "--noheadings", "-o", "vg_uuid,lv_count"]) == before_vgs, "pre-existing VGs changed")
        success = True
        print(json.dumps({"status": "passed", "device": loop, "poolTask": pool_task, "volumeTask": volume_task,
                          "deleteVolumeTask": delete_volume_task, "deletePoolTask": delete_pool_task}))
    finally:
        api.close()
        if success:
            remote.run(["losetup", "-d", loop])
            remote.run(["rm", image])
            remote.run(["rm", "/etc/quickstart/storage/test-disks.json"])
            remote.run(["rmdir", base])


if __name__ == "__main__":
    main()
