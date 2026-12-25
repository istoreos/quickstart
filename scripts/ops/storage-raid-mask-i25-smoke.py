#!/usr/bin/env python3
"""Create and delete a RAID1 through signed legacy routes on two test loops."""

import importlib.util
import argparse
import json
from pathlib import Path
import re
import secrets

helper = Path(__file__).with_name("storage-filesystem-smoke.py")
spec = importlib.util.spec_from_file_location("storage_smoke", helper)
smoke = importlib.util.module_from_spec(spec)
spec.loader.exec_module(smoke)

base = "/etc/quickstart/storage/test-disks"
images = [base + "/quickstart-raid-r7-" + suffix + ".img" for suffix in ("a", "b")]


def check(ok, message):
    if not ok:
        raise smoke.SmokeError(message)


def legacy(api, action, body):
    preview = api.request("POST", "/cgi-bin/luci/istore/storage/v1/raid/prepare/", {"action": action, "body": body})
    ticket = preview.get("ticket")
    check(isinstance(ticket, str) and ticket, "missing RAID confirmation")
    payload = json.dumps(body, ensure_ascii=False, separators=(",", ":"))
    raw = api.remote.run([
        "curl", "-fsS", "--max-time", "180", "--unix-socket", "/var/run/quickstart/http.sock",
        "-H", "X-Forwarded-Sid: " + api.sid, "-H", "X-Forwarded-Token: " + api.token,
        "-H", "Origin: http://localhost", "-H", "Sec-Fetch-Site: same-origin",
        "-H", "Content-Type: application/json", "-H", "X-Storage-Confirmation: " + ticket,
        "-H", "Idempotency-Key: raid-mask-r7-" + secrets.token_hex(12),
        "--data-binary", "@-", "http://localhost/cgi-bin/luci/istore/" + action + "/"
    ], input_text=payload, timeout=200)
    response = json.loads(raw)
    check(response.get("success", 0) == 0 and ("result" in response or "success" in response), "RAID task failed: " + str(response))
    return response


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--resume", action="store_true", help="verify and delete the existing enrolled test array")
    parser.add_argument("--cleanup", action="store_true", help="detach images after a verified successful array deletion")
    args = parser.parse_args()
    remote = smoke.Remote("root@192.168.9.211")
    check("iStoreOS" in remote.run(["cat", "/etc/openwrt_release"]), "wrong device")
    check(remote.run(["findmnt", "-n", "-o", "SOURCE", "-T", "/overlay"]).strip() == "/dev/nvme0n1p3", "overlay changed")
    if args.cleanup:
        check("unused devices: <none>" in remote.run(["cat", "/proc/mdstat"]), "array still active")
        for path in [base, "/etc/quickstart/storage/test-disks.json", *images]:
            remote.run(["test", "-e", path])
        loops = [remote.run(["losetup", "-j", image]).split(":", 1)[0] for image in images]
        check(len(set(loops)) == 2 and all(re.fullmatch(r"/dev/loop[0-9]+", loop) for loop in loops), "loop identity changed")
        for loop, image in zip(loops, images):
            remote.run(["losetup", "-d", loop])
            remote.run(["rm", image])
        remote.run(["rm", "/etc/quickstart/storage/test-disks.json"])
        remote.run(["rmdir", base])
        print(json.dumps({"status": "passed", "cleanup": True, "loops": loops}))
        return
    before_vgs = remote.run(["vgs", "--noheadings", "-o", "vg_uuid,lv_count"])
    if args.resume:
        for path in [base, "/etc/quickstart/storage/test-disks.json", *images]:
            remote.run(["test", "-e", path])
        loops = [remote.run(["losetup", "-j", image]).split(":", 1)[0] for image in images]
    else:
        check("unused devices: <none>" in remote.run(["cat", "/proc/mdstat"]), "existing array")
        for path in [base, "/etc/quickstart/storage/test-disks.json", *images]:
            remote.run(["test", "!", "-e", path])
        remote.run(["mkdir", "-m", "0700", base])
        for image in images:
            remote.run(["dd", "if=/dev/zero", "of=" + image, "bs=1M", "count=0", "seek=512"])
        remote.run(["/tmp/storage-test-enroll-i25", "raid"])
        loops = [remote.run(["losetup", "-f", "--show", "-P", image]).strip() for image in images]
    check(len(set(loops)) == 2 and all(re.fullmatch(r"/dev/loop[0-9]+", loop) for loop in loops), "loop identity changed")
    api = smoke.QuickStartAPI(remote)
    success = False
    try:
        if args.resume:
            snapshot = smoke.inventory(api, True)
            matches = [r for r in snapshot["resources"] if r.get("kind") == "md" and
                       len(r.get("parents", [])) == 2 and all(any(
                           next((p.get("currentPath", "") for p in snapshot["resources"] if p.get("id") == parent), "").startswith(loop + "p")
                           for loop in loops) for parent in r.get("parents", []))]
            check(len(matches) == 1, "existing test array not unique")
            md = matches[0]["currentPath"]
        else:
            created = legacy(api, "raid/create", {"level": "raid1", "devicePaths": loops})
            md = created.get("result", {}).get("path")
        check(isinstance(md, str) and re.fullmatch(r"/dev/md[0-9]+", md), "array path missing")
        snapshot = smoke.inventory(api, True)
        array = next((r for r in snapshot["resources"] if r.get("kind") == "md" and r.get("currentPath") == md), None)
        check(array is not None and len(array.get("parents", [])) == 2, "array membership missing")
        members = [next(r["currentPath"] for r in snapshot["resources"] if r["id"] == parent) for parent in array["parents"]]
        check(all(any(path.startswith(loop + "p") for loop in loops) for path in members), "unapproved member")
        check(" /etc/hotplug.d/block " not in remote.run(["cat", "/proc/1/mountinfo"]), "mask remains")
        remote.run(["test", "!", "-e", "/run/quickstart/hotplug-mask.json"])
        legacy(api, "raid/delete", {"path": md, "members": members, "mountPath": ""})
        check("unused devices: <none>" in remote.run(["cat", "/proc/mdstat"]), "array remains")
        check(remote.run(["vgs", "--noheadings", "-o", "vg_uuid,lv_count"]) == before_vgs, "VG changed")
        success = True
        print(json.dumps({"status": "passed", "loops": loops, "array": md, "members": members}))
    finally:
        api.close()
        if success:
            for loop, image in zip(loops, images):
                remote.run(["losetup", "-d", loop])
                remote.run(["rm", image])
            remote.run(["rm", "/etc/quickstart/storage/test-disks.json"])
            remote.run(["rmdir", base])


if __name__ == "__main__":
    main()
