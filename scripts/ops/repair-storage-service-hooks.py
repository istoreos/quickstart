#!/usr/bin/env python3
"""Explicit operator repair only; never called by boot, migration or package install.

Dry-run by default. Refuse anything other than an exact known QuickStart patch.
Native/upgraded/custom scripts without QuickStart references are left untouched.
"""
import argparse
import hashlib
import json
import re
import shlex
import subprocess

SERVICES = ("dockerd", "lighthost", "lighthost-incus")
GUARD = b"/usr/libexec/quickstart-storage-guard"


def undo(service, current, original):
    if GUARD not in current:
        return None
    if not original or GUARD in original:
        raise ValueError(f"{service}: no trusted unguarded backup; left untouched")
    if service == "dockerd":
        native = b"procd_set_param command /usr/bin/dockerd"
        if original.count(native) != 2:
            raise ValueError("dockerd: unrecognized backup")
        candidates = [original.replace(native, b"procd_set_param command " + GUARD + b" run")]
    else:
        anchor = b"start_service() {\n"
        if original.count(anchor) != 1:
            raise ValueError(f"{service}: unrecognized backup")
        modes = [b"host-check"] if service == "lighthost" else [b"host-check", b"host-incus-check"]
        candidates = [original.replace(anchor, anchor + b"\t" + GUARD + b" " + mode + b" || return 1\n", 1) for mode in modes]
    if current not in candidates:
        raise ValueError(f"{service}: contains additional or unknown changes; left untouched")
    return original


def sha(data):
    return hashlib.sha256(data).hexdigest()


def remote(target, command, data=None):
    return subprocess.run(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", target, command], input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=True).stdout


def read(target, path):
    quoted = shlex.quote(path)
    meta = remote(target, f"test -f {quoted} && test ! -L {quoted} && stat -c '%u %a %h %s' {quoted}").decode().split()
    uid, mode, links, size = int(meta[0]), int(meta[1], 8), int(meta[2]), int(meta[3])
    if uid != 0 or mode & 0o022 or links != 1 or size > 128 * 1024:
        raise ValueError(f"untrusted file: {path}")
    return remote(target, "cat " + quoted), mode


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", default="root@192.168.30.7")
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--backup-dir", default="/root/quickstart-backups/native-service-boundary-20261125")
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9_.@:-]+", args.target) or args.target.startswith("-"):
        parser.error("invalid SSH target")
    if not re.fullmatch(r"/root/quickstart-backups/[A-Za-z0-9_-]+", args.backup_dir):
        parser.error("backup must be a named directory under /root/quickstart-backups")
    plans = []
    for service in SERVICES:
        path = "/etc/init.d/" + service
        current, mode = read(args.target, path)
        backup = path + ".quickstart-before-guard"
        original = read(args.target, backup)[0] if GUARD in current else None
        restored = undo(service, current, original)
        plans.append((service, path, backup, current, restored, mode))
    result = {"mode": "apply" if args.apply else "dry-run", "services": []}
    for service, path, backup, current, restored, mode in plans:
        entry = {"service": service, "before": sha(current), "action": "preserved-native-or-custom" if restored is None else "undo-exact-quickstart-patch", "after": sha(current if restored is None else restored)}
        if args.apply and restored is not None:
            # Check both files again after staging; preserve mode and the exact
            # inspected current script. No service reload/start is performed.
            script = f"""set -eu
umask 077
test ! -L /etc/init.d
test ! -L '{path}'
test ! -L '{backup}'
mkdir -p '{args.backup_dir}'
test ! -L '{args.backup_dir}'
tmp=$(mktemp '/etc/init.d/.quickstart-undo-XXXXXX')
trap 'rm -f "$tmp"' EXIT
cat > "$tmp"
test "$(sha256sum "$tmp" | cut -d ' ' -f1)" = '{sha(restored)}'
test "$(sha256sum '{path}' | cut -d ' ' -f1)" = '{sha(current)}'
test "$(sha256sum '{backup}' | cut -d ' ' -f1)" = '{sha(restored)}'
test ! -e '{args.backup_dir}/{service}.guarded'
cp -p '{path}' '{args.backup_dir}/{service}.guarded'
chmod {mode:o} "$tmp"
test ! -L '{path}'
test "$(sha256sum '{path}' | cut -d ' ' -f1)" = '{sha(current)}'
mv "$tmp" '{path}'
sha256sum '{path}'
"""
            remote(args.target, "sh -c " + shlex.quote(script), restored)
            actual, actual_mode = read(args.target, path)
            if actual != restored or actual_mode != mode:
                raise ValueError(f"{service}: repair readback failed; inspect backup")
        result["services"].append(entry)
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
