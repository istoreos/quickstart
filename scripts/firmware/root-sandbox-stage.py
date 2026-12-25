#!/usr/bin/env python3
"""Stage the reviewed iStoreOS mount_root seam in an owned firmware tree.

Never patches a running system. The caller builds a new firmware artifact and
must test its pre-root dependencies and actual cold boot separately.
"""
import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import shutil
import sys
import tempfile

BASE_SHA = "e0035736317e79d4f5f884eb6e997973eb939c25d5ed1ee26ac0a98fb3fd2ccb"
FILES = ["/usr/sbin/mount_root", "/usr/libexec/quickstart-storage-guard", "/usr/sbin/thin_check", "/sbin/lvm", "/sbin/dmsetup", "/usr/bin/lsblk", "/lib/preinit/80_lvm2"]
FILES_V6 = ["/usr/sbin/mount_root", "/usr/sbin/quickstart", "/usr/sbin/thin_check", "/sbin/lvm", "/sbin/dmsetup", "/usr/bin/lsblk", "/lib/preinit/80_lvm2"]


def replace_once(raw, before, after):
    if raw.count(before) != 1:
        raise ValueError("firmware seam changed: " + before.splitlines()[0])
    return raw.replace(before, after, 1)


def patch(raw, root_commit=False, single_binary=False, internal_command=False):
    if single_binary and not internal_command:
        raise ValueError("v6 storage-guard boot command is retired; use --storage-internal")
    raw = replace_once(raw, "mount_extroot()\n{\n", """mount_extroot()
{
	# Managed root selection precedes the legacy extroot configuration.
	/usr/libexec/quickstart-storage-guard root-sandbox-prepare
	local qs_ret=$?
	case "$qs_ret" in
		0) QS_ROOT_SANDBOX=1; return 0 ;;
		10) ;; # No managed association: retain native legacy behavior.
		*) QS_ROOT_SANDBOX_FAILED=1; log 'managed sandbox not prepared; use base without replaying legacy extroot'; return 1 ;;
	esac
""")
    raw = replace_once(raw, "\tlocal overlaydir=$2\n\n\tif [ -f", """\tlocal overlaydir=$2

	# Managed roots never consume legacy reset/commit/upgrading markers.
	# The guard has already checked the private volume marker and directories.
	if [ "$QS_ROOT_SANDBOX" = 1 ]; then
		prepare_primary_overlay_after_merge
		touch "$overlaydir/.clean"
		return 0
	fi

	if [ -f""")
    raw = replace_once(raw, "\tif [ \"$overlaydir\" = \"/ext_overlay\" ]; then\n", """\tif [ "$QS_ROOT_SANDBOX" = 1 ]; then
		if [ "$overlaydir" != /ext_overlay ] || ! /usr/libexec/quickstart-storage-guard root-sandbox-bind; then
			# Normal unmount only. Do not continue on an unverified managed root.
			mountpoint -q /mnt/etc/quickstart/storage && umount /mnt/etc/quickstart/storage
			umount /mnt || return 1
			mountpoint -q /ext_overlay && { umount /ext_overlay || return 1; }
			QS_ROOT_SANDBOX=
			overlaydir=/overlay
			mount -o noatime,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work -t overlay 'overlayfs:/overlay' /mnt || return 1
		fi
	fi

	if [ "$overlaydir" = "/ext_overlay" ]; then
""")
    raw = replace_once(raw, "\tif mountpoint -q /tmp/extroot/overlay; then\n", "\tif [ \"$QS_ROOT_SANDBOX_FAILED\" != 1 ] && mountpoint -q /tmp/extroot/overlay; then\n")
    raw = replace_once(raw, "\tpost_extroot >/dev/null 2>&1\n", """\tpost_extroot >/dev/null 2>&1

	if [ "$QS_ROOT_SANDBOX" = 1 ]; then
		# Immutable owner after pivot; a failed observation is never success.
		inlog /rom/usr/libexec/quickstart-storage-guard root-sandbox-verify || log 'managed sandbox boot remains unverified'
	fi
""")
    if root_commit:
        # Only the new commit owner normalizes private overlay identities.
        # Pin the supported non-indexed, fully materialized root profile.
        before = 'mount -o noatime,lowerdir='
        if raw.count(before) != 2:
            raise ValueError('v5 overlay profile seam changed')
        raw = raw.replace(before, 'mount -o noatime,index=off,nfs_export=off,metacopy=off,redirect_dir=nofollow,lowerdir=')
    if single_binary:
        raw = raw.replace('/rom/usr/libexec/quickstart-storage-guard ', '/rom/usr/sbin/quickstart storage-internal ')
        raw = raw.replace('/usr/libexec/quickstart-storage-guard ', '/usr/sbin/quickstart storage-internal ')
    return raw


def estimator_entry(root):
    root = root.resolve(strict=True)
    if root == Path('/') or any(Path(name) == root or Path(name) in root.parents for name in ['/rom', '/overlay', '/ext_overlay']):
        raise ValueError('owned offline firmware tree required')
    marker = root / '.qs-firmware-owned'
    if not marker.is_file() or marker.is_symlink():
        raise ValueError('owned offline firmware marker required')
    entry = root / 'usr/sbin/thin_metadata_size'
    for parent in entry.parents:
        if parent == root:
            break
        if parent.is_symlink():
            raise ValueError('estimator parent symlink refused')
    if entry.exists() or entry.is_symlink():
        if not entry.is_symlink() or entry.readlink() != Path('thin_check'):
            raise ValueError('existing estimator entry is preserved')
    return entry


def stage_runtime_entry(root):
    entry = estimator_entry(root)
    tool = entry.parent / 'thin_check'
    if not tool.is_file() or tool.is_symlink():
        raise ValueError('reviewed regular thin toolbox required')
    if not entry.is_symlink():
        entry.symlink_to('thin_check')


def stage(root, guard, thin, root_restore=False, root_reset=False, root_reset_config=False, root_commit=False, single_binary=False, internal_command=False):
    if internal_command and not single_binary:
        raise ValueError("v7 internal command requires one quickstart binary")
    if single_binary and not root_commit:
        raise ValueError("v6 single-binary stage requires the reviewed root-commit seam")
    root = root.resolve(strict=True)
    protected = [Path(p) for p in ("/rom", "/overlay", "/ext_overlay")]
    if root == Path("/") or any(root == p or p in root.parents for p in protected) or not (root / ".qs-firmware-owned").is_file():
        raise ValueError("owned offline firmware tree marker required")
    script = root / "usr/sbin/mount_root"
    original = script.read_bytes()
    if hashlib.sha256(original).hexdigest() != BASE_SHA:
        raise ValueError("mount_root is not the reviewed baseline")
    # Validate the entire input and all hooks before any output mutation.
    patched = patch(original.decode(), root_commit=root_commit, single_binary=single_binary, internal_command=internal_command).encode()
    files = FILES_V6 if single_binary else FILES
    if root_commit:
        estimator_entry(root)  # Refuse a conflicting entry before any writes.
    for src in (guard, thin):
        if not src.is_file() or src.is_symlink():
            raise ValueError("regular executable input required")
    # !ventoy is an ancillary asset directory in the reviewed image.
    kernels = [p for p in (root / "lib/modules").iterdir() if re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:[-.A-Za-z0-9_]*)", p.name)]
    if len(kernels) != 1 or not kernels[0].is_dir():
        raise ValueError("one exact firmware kernel required")
    for name in files:
        target = root / name.lstrip("/")
        if name not in (files[1], files[2]) and (not target.is_file() or target.is_symlink()):
            raise ValueError("missing immutable dependency: " + name)
    manifest_target = root / "usr/share/quickstart/root-sandbox.json"
    for path in [root / name.lstrip("/") for name in files] + [manifest_target]:
        for component in (path, *path.parents):
            if component == root:
                break
            if component.is_symlink():
                raise ValueError("refuse output symlink: " + str(component))
    # Preserve the descriptor walk trust policy in the NEW offline artifact.
    # The reviewed ROM has group-writable /usr/share metadata.
    for path in [root / name.lstrip("/") for name in files] + [manifest_target]:
        for component in path.parents:
            if component == root:
                break
            if component.exists():
                component.chmod(component.stat().st_mode & ~0o022)
    for src, name in ((guard, files[1]), (thin, files[2])):
        target = root / name.lstrip("/")
        target.parent.mkdir(parents=True, exist_ok=True, mode=0o755)
        target.parent.chmod(target.parent.stat().st_mode & ~0o022)
        if target.is_symlink():
            raise ValueError("refuse dependency symlink")
        shutil.copyfile(src, target)
        target.chmod(0o755)
    script.write_bytes(patched)
    script.chmod(0o755)
    if root_commit:
        stage_runtime_entry(root)
    manifest = {"version": 7 if single_binary else 5 if root_commit else 4 if root_reset_config else 3 if root_reset else 2 if root_restore else 1, "protocol": "quickstart-root-sandbox-v1", "kernel": kernels[0].name,
                "files": {name: hashlib.sha256((root / name.lstrip("/")).read_bytes()).hexdigest() for name in files}}
    manifest_target.parent.mkdir(parents=True, exist_ok=True, mode=0o755)
    manifest_target.parent.chmod(manifest_target.parent.stat().st_mode & ~0o022)
    with tempfile.NamedTemporaryFile(mode="w", dir=manifest_target.parent, delete=False) as temporary:
        temporary.write(json.dumps(manifest, sort_keys=True, separators=(",", ":")))
        temporary.flush()
        os.fsync(temporary.fileno())
        os.fchmod(temporary.fileno(), 0o444)
    os.replace(temporary.name, manifest_target)
    print("owned firmware seam staged; cold boot verification still required")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, required=True)
    executable = parser.add_mutually_exclusive_group(required=True)
    executable.add_argument("--guard", type=Path, help="legacy v1-v5 guard")
    executable.add_argument("--quickstart", type=Path, help="single quickstart binary; requires --storage-internal")
    parser.add_argument("--thin-check", type=Path, required=True)
    parser.add_argument("--root-restore", action="store_true", help="Version-2 external restore intent boot gate; requires matching new guard and separate cold-boot acceptance")
    parser.add_argument("--root-reset", action="store_true", help="Version-3 immutable reset owner (includes restore); requires matching new guard and separate cold-boot acceptance")
    parser.add_argument("--root-reset-config", action="store_true", help="Version-4 reset with signed independent mount configuration gate (includes reset/restore); requires matching new guard and separate cold-boot acceptance")
    parser.add_argument("--root-commit", action="store_true", help="Version-5 immutable base commit owner (includes reset/restore); requires mandatory offline base generation provisioning and separate cold-boot acceptance")
    parser.add_argument("--storage-internal", action="store_true", help="Stage v7 single-binary firmware with the storage-internal command; requires --quickstart")
    args = parser.parse_args()
    try:
        stage(args.root, args.quickstart or args.guard, args.thin_check, args.root_restore, args.root_reset, args.root_reset_config, args.root_commit, args.quickstart is not None, args.storage_internal)
    except (OSError, ValueError) as exc:
        sys.exit(str(exc))
