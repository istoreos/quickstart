#!/usr/bin/env python3
"""Destructive QuickStart EXT4 format/mount smoke test for an explicit lab disk."""

from __future__ import annotations

import argparse
import json
import re
import secrets
import shlex
import subprocess
import sys
import time
from pathlib import PurePosixPath


class SmokeError(RuntimeError):
    pass


class Remote:
    def __init__(self, host: str) -> None:
        if not re.fullmatch(r"(?:[A-Za-z0-9_.-]+@)?[A-Za-z0-9_.:-]+", host):
            raise SmokeError("invalid SSH target")
        self.host = host

    def run(self, argv: list[str], *, input_text: str | None = None, timeout: int = 30) -> str:
        result = subprocess.run(
            [
                "ssh",
                "-o",
                "BatchMode=yes",
                "-o",
                "ConnectTimeout=8",
                self.host,
                shlex.join(argv),
            ],
            input=input_text,
            text=True,
            capture_output=True,
            timeout=timeout,
        )
        if result.returncode != 0:
            detail = (result.stderr or result.stdout).strip().splitlines()
            raise SmokeError(detail[-1] if detail else f"remote command failed: {argv[0]}")
        return result.stdout


class QuickStartAPI:
    def __init__(self, remote: Remote) -> None:
        self.remote = remote
        created = json.loads(remote.run(["ubus", "call", "session", "create", json.dumps({"timeout": 600})]))
        self.sid = created.get("ubus_rpc_session", "")
        if not re.fullmatch(r"[a-f0-9]{32}", self.sid) or self.sid == "0" * 32:
            raise SmokeError("failed to create bounded smoke session")
        self.token = secrets.token_urlsafe(32)
        remote.run(
            [
                "ubus",
                "call",
                "session",
                "set",
                json.dumps(
                    {
                        "ubus_rpc_session": self.sid,
                        "values": {"username": "root", "token": self.token},
                    },
                    separators=(",", ":"),
                ),
            ]
        )

    def close(self) -> None:
        if self.sid:
            try:
                self.remote.run(
                    ["ubus", "call", "session", "destroy", json.dumps({"ubus_rpc_session": self.sid})]
                )
            finally:
                self.sid = ""
                self.token = ""

    def request(self, method: str, path: str, body: object | None = None, timeout: int = 120) -> object:
        if not path.startswith("/cgi-bin/luci/istore/storage/v1/"):
            raise SmokeError("API path escaped storage v1")
        argv = [
            "curl",
            "-fsS",
            "--max-time",
            str(timeout),
            "--unix-socket",
            "/var/run/quickstart/http.sock",
            "-H",
            f"X-Forwarded-Sid: {self.sid}",
            "-H",
            f"X-Forwarded-Token: {self.token}",
            "-H",
            "Origin: http://localhost",
            "-H",
            "Sec-Fetch-Site: same-origin",
        ]
        payload = None
        if method == "POST":
            # Signed plans contain json.RawMessage bytes. Match browser
            # JSON.stringify semantics so non-ASCII confirmation text is not
            # rewritten to \uXXXX and rejected by the HMAC validation.
            payload = json.dumps(body, ensure_ascii=False, separators=(",", ":"))
            argv.extend(["-H", "Content-Type: application/json", "--data-binary", "@-"])
        elif method != "GET":
            raise SmokeError("unsupported API method")
        argv.append("http://localhost" + path)
        raw = self.remote.run(argv, input_text=payload, timeout=timeout + 10)
        try:
            response = json.loads(raw)
        except json.JSONDecodeError as error:
            raise SmokeError("storage API returned non-JSON data") from error
        if response.get("success") != 0:
            raise SmokeError(response.get("detail") or response.get("error") or "storage API rejected request")
        return response.get("result")

    def task(self, task_id: str, timeout: int = 240) -> dict[str, object]:
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            result = self.request("GET", f"/cgi-bin/luci/istore/storage/v1/task/?id={task_id}")
            if not isinstance(result, dict) or result.get("id") != task_id:
                raise SmokeError("task lookup returned another task")
            if result.get("state") not in ("queued", "running"):
                if result.get("state") != "succeeded":
                    raise SmokeError(str(result.get("error") or "storage task failed"))
                return result
            time.sleep(1)
        raise SmokeError("storage task did not finish before timeout")


def resource_children(resources: list[dict[str, object]], parent_id: str) -> list[dict[str, object]]:
    return [item for item in resources if parent_id in item.get("parents", [])]


def root_disks(remote: Remote) -> set[str]:
    disks: set[str] = set()
    for target in ("/overlay", "/rom", "/boot"):
        try:
            source = remote.run(["findmnt", "-n", "-o", "SOURCE", target]).strip().split("[", 1)[0]
        except SmokeError:
            continue
        if not source.startswith("/dev/"):
            continue
        name = PurePosixPath(source).name
        try:
            remote.run(["test", "-f", f"/sys/class/block/{name}/partition"])
            resolved = remote.run(["readlink", "-f", f"/sys/class/block/{name}"]).strip()
            parent = PurePosixPath(resolved).parent.name
        except SmokeError:
            parent = name
        disks.add("/dev/" + parent)
    return disks


def validate_target(remote: Remote, disk: str, confirm_disk: str) -> None:
    if disk != confirm_disk or not re.fullmatch(r"/dev/[A-Za-z0-9._-]+", disk):
        raise SmokeError("--confirm-disk must exactly match the explicit /dev path")
    fields = remote.run(["lsblk", "-dn", "-b", "-o", "TYPE,RO,SIZE", disk]).split()
    if len(fields) != 3 or fields[0] != "disk" or fields[1] != "0" or int(fields[2]) < 256 * 1024 * 1024:
        raise SmokeError("target is not a writable disk of at least 256 MiB")
    if disk in root_disks(remote):
        raise SmokeError("refusing to use the boot, ROM, or overlay disk")
    if remote.run(["lsblk", "-dn", "-o", "TYPE", disk]).strip() != "disk":
        raise SmokeError("target changed during validation")


def inventory(api: QuickStartAPI, refresh: bool = False) -> dict[str, object]:
    suffix = "?refresh=1" if refresh else ""
    result = api.request("GET", "/cgi-bin/luci/istore/storage/v1/inventory/" + suffix, timeout=120)
    if not isinstance(result, dict) or result.get("readState") != "fresh" or not isinstance(result.get("resources"), list):
        raise SmokeError("fresh storage inventory unavailable")
    return result


def apply_preview(api: QuickStartAPI, path: str, preview: dict[str, object], key_prefix: str) -> str:
    confirmation = preview.get("confirmation")
    plan = preview.get("plan")
    if not isinstance(confirmation, str) or not isinstance(plan, dict):
        raise SmokeError("preview is incomplete")
    result = api.request(
        "POST",
        path,
        {
            "plan": plan,
            "idempotencyKey": key_prefix + secrets.token_hex(12),
            "confirmation": confirmation,
            "acknowledged": True,
        },
    )
    task_id = result.get("id") if isinstance(result, dict) else None
    if not isinstance(task_id, str) or not re.fullmatch(r"[a-f0-9]{64}", task_id):
        raise SmokeError("apply did not return a durable task ID")
    api.task(task_id)
    return task_id


def verify(remote: Remote, partition: str, mount_point: str, expected_uuid: str) -> dict[str, str]:
    blkid = dict(
        line.split("=", 1)
        for line in remote.run(["blkid", "-o", "export", partition]).splitlines()
        if "=" in line
    )
    if blkid.get("TYPE") != "ext4" or blkid.get("UUID", "").lower() != expected_uuid.lower():
        raise SmokeError("actual EXT4 identity does not match the reviewed plan")
    features = remote.run(["tune2fs", "-l", partition])
    feature_line = next((line for line in features.splitlines() if line.startswith("Filesystem features:")), "")
    if "has_journal" not in feature_line.split():
        raise SmokeError("default EXT4 journal is not enabled")
    mounted = remote.run(["findmnt", "-n", "-o", "SOURCE,FSTYPE,TARGET", mount_point]).split()
    if len(mounted) != 3 or mounted[1:] != ["ext4", mount_point]:
        raise SmokeError("EXT4 mount result is incomplete")
    fstab = remote.run(["uci", "show", "fstab"])
    section = "quickstart_storage_" + expected_uuid.replace("-", "").lower()
    required = {
        f"fstab.{section}.uuid='{expected_uuid}'",
        f"fstab.{section}.target='{mount_point}'",
        f"fstab.{section}.enabled='1'",
        f"fstab.{section}.fstype='ext4'",
    }
    if not required.issubset(set(fstab.splitlines())):
        raise SmokeError("OpenWrt fstab policy does not match the reviewed mount")
    marker = str(PurePosixPath(mount_point) / ".quickstart-storage-smoke")
    remote.run(["dd", "if=/dev/zero", "of=" + marker, "bs=4096", "count=1", "conv=fsync"])
    remote.run(["test", "-s", marker])
    remote.run(["rm", "-f", marker])
    return {"partition": partition, "uuid": expected_uuid, "mountPoint": mount_point, "journal": "enabled"}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="root@192.168.30.7")
    parser.add_argument("--disk", required=True)
    parser.add_argument("--confirm-disk", required=True)
    parser.add_argument("--mount-point", default="/mnt/quickstart-ext4-smoke")
    parser.add_argument("--destructive", action="store_true")
    args = parser.parse_args()
    if not args.destructive:
        raise SmokeError("--destructive is required")
    if not re.fullmatch(r"/mnt/[A-Za-z0-9._-]+", args.mount_point):
        raise SmokeError("mount point must be one direct child of /mnt")

    remote = Remote(args.host)
    validate_target(remote, args.disk, args.confirm_disk)
    api = QuickStartAPI(remote)
    task_ids: list[str] = []
    try:
        snapshot = inventory(api, True)
        resources = snapshot["resources"]
        disk = next((item for item in resources if item.get("kind") == "disk" and item.get("currentPath") == args.disk), None)
        if not disk or disk.get("readOnly") or disk.get("protected"):
            raise SmokeError("selected disk is absent, read-only, or protected by QuickStart")
        parts = [item for item in resource_children(resources, str(disk["id"])) if item.get("kind") == "partition"]
        if len(parts) != 1 or parts[0].get("filesystem") != "ext4":
            raise SmokeError("simple smoke requires one existing ordinary EXT4 partition")
        part = parts[0]
        if part.get("owner") not in ("", "system", "unknown", None):
            raise SmokeError("selected partition belongs to another storage owner")

        scope: dict[str, object] = {"diskId": disk["id"]}
        status = api.request("POST", "/cgi-bin/luci/istore/storage/v1/editor/inspect/", scope)
        if not isinstance(status, dict) or not isinstance(status.get("scope"), dict):
            raise SmokeError("editor inspection is incomplete")
        baseline = status["scope"].get("baseline")
        if not isinstance(baseline, str) or not baseline:
            raise SmokeError("editor inspection did not bind a baseline")
        if isinstance(status.get("unmount"), dict):
            task_ids.append(
                apply_preview(api, "/cgi-bin/luci/istore/storage/v1/plans/apply/", status["unmount"], "smoke-unmount-")
            )
            inventory(api, True)
            status = api.request(
                "POST",
                "/cgi-bin/luci/istore/storage/v1/editor/inspect/",
                {"diskId": disk["id"], "baseline": baseline},
            )
        ready = status.get("ready") if isinstance(status, dict) else None
        if not isinstance(ready, dict):
            raise SmokeError("disk is not ready after the reviewed unmount")

        operation = {
            "id": "ext4-smoke-format",
            "kind": "format",
            "resourceId": part["id"],
            "purpose": "files",
            "filesystem": "ext4",
            "ext4Journal": True,
            "mountPoint": args.mount_point,
        }
        preview = api.request(
            "POST",
            "/cgi-bin/luci/istore/storage/v1/editor/plans/",
            {"ready": ready, "operations": [operation]},
        )
        reviewed = preview.get("operations") if isinstance(preview, dict) else None
        if (
            not isinstance(reviewed, list)
            or len(reviewed) != 1
            or reviewed[0].get("filesystem") != "ext4"
            or reviewed[0].get("ext4Journal") is not True
            or reviewed[0].get("mountPoint") != args.mount_point
        ):
            raise SmokeError("review substituted the requested EXT4 policy")
        expected_uuid = reviewed[0].get("fsUUID")
        if not isinstance(expected_uuid, str):
            raise SmokeError("review did not bind the new filesystem UUID")
        task_ids.append(
            apply_preview(api, "/cgi-bin/luci/istore/storage/v1/layout/apply/", preview, "smoke-format-")
        )
        inventory(api, True)
        result = verify(remote, str(part["currentPath"]), args.mount_point, expected_uuid)
        print(json.dumps({"status": "passed", "disk": args.disk, "tasks": task_ids, **result}, indent=2))
        return 0
    finally:
        api.close()


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (SmokeError, subprocess.TimeoutExpired) as error:
        print(f"storage smoke failed: {error}", file=sys.stderr)
        raise SystemExit(1)
