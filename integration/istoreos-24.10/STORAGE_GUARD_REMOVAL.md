# Removing the `quickstart storage-guard` entry point

Status: design; the current integration demo still calls `storage-guard` for
device-mapper and loop events. Do not remove the entry point until the gates
below pass. Quickstart does not install or replace firmware hotplug scripts.

## Goal and task tree

Goal: the released Quickstart package contains one executable and no active
`storage-guard` entry point or system hotplug dependency, while managed root,
volume boot, recovery and third-party auto-mount retain their behavior.

- [x] Publish atomic VG ownership lists and ordinary-disk skip/fence files.
- [x] Move active Quickstart boot/recovery calls to `storage-internal` in the
  same executable; preserve the independent worker process.
- [x] Stage a v7 immutable firmware seam and audit its binary hashes; preserve
  old manifests and the legacy command for v6 compatibility.
- [x] Migrate only exact historical Quickstart volume boot scripts on startup.
- [x] Accept a v3 firmware-owned hotplug marker without executing a guard
  readiness probe; retain the v2 path while older system scripts are present.
- [ ] Firmware developer implements and tests DM/loop add/remove policy in
  system code and publishes the v3 marker. The Quickstart reference `10-mount`
  remains a v2 example until that implementation is reviewed.
- [ ] Build and cold-boot a v7 firmware image. Test rollback to every supported
  older image and delayed DM/loop remove after number reuse.
- [ ] Remove the legacy dispatcher and hotplug implementation only after the
  firmware gates pass; audit upgraded device images for stale boot hooks and
  standalone binaries.

## Target contract

The system's block hotplug path must never execute Quickstart. Quickstart
publishes root-owned, atomically replaced data files; firmware interprets them
and owns the final mount decision. Keep one `/usr/sbin/quickstart` binary. Boot
and interrupted-recovery jobs may execute that same binary as a separate
process: their process isolation is required even after the `storage-guard`
name disappears.

| Event | Current behavior | Required owner after migration |
| --- | --- | --- |
| Ordinary disk add/remove | Temporary exact `DEVNAME` skip list; otherwise native `block hotplug` | Keep the existing firmware file contract and event fence. |
| Owned LVM add | Stable VG UUID lists suppress native mounting | Keep the lists; firmware must pin and recheck identity before admitting an unknown `dm-N` to native mounting. |
| Unknown LVM/other DM add | Guard pins the device, then calls native `block hotplug` | Firmware/fstools must preserve automatic mounting without a reusable-name race. |
| DM remove | Guard suppresses all removes | Define third-party unmount ownership and event-time identity in the system layer. An absent sysfs node or a reused `dm-N` must never unmount a replacement. |
| Quickstart guest loop add | Guard checks loop status and ownership label | Firmware/fstools must classify a pinned loop device by backing identity and flags; other programs' loops retain their native behavior. |
| Loop remove | Guard suppresses removes | Define owner-driven unmount and safe handling of delayed removes in the system layer. |

The VG UUID lists identify a *volume group*, not an individual mapping. The
demo currently skips all LVs in an owned VG. Any change to that product rule
needs an explicit per-LV stable identifier. Do not persist `dm-N` or `loopN` as
an ownership key. A shell check of `/sys/class/block/dm-N/dm/uuid` followed by
`/sbin/block hotplug` leaves a replacement window; move the pin/recheck and
mount/unmount decision to a system component that can bind them together.

The kernel's DM-specific `DM_UUID` uevent fields describe `change` events;
the firmware design must not assume they accompany `remove`. In particular,
skipping every DM remove preserves the current guard behavior but may leave
third-party mounts for their owners to clean up. Passing every DM remove to
`block hotplug` can act on a different mapping if the number was reused.
Resolve this with the firmware developer using an event-time identity or
owner-driven unmount protocol, and test delayed remove after `dm-N` reuse.

## Quickstart migration

1. Version the firmware contract. The storage editor's readiness check must
   verify the installed system script/capability contract, not execute
   `quickstart storage-guard hotplug-version`. Until a firmware implementation
   advertises the new contract, keep the editor fail-closed. Startup clears
   stale transient skip/fence data as it does today.
2. Replace the `10-mount` demo and corresponding patch with a firmware-owned
   implementation. Keep the ordinary disk skip and queue fence. Move DM and
   loop decisions to the appropriate system layer; the reference script must
   contain no call to `/usr/sbin/quickstart`.
3. Move boot, pre-root sandbox, and recovery entry points to a clearly named
   internal command of the **same** Quickstart binary. Preserve exit codes,
   immutable-ROM execution, deadlines, pinned file descriptors, and the
   independent child process for freeze/thaw and root snapshot operations.
   Update `/etc/init.d/quickstart-volumes`, readiness probes, and live tests.
4. Stage a new immutable root-sandbox firmware manifest and `mount_root`
   script that call the new internal command. Version 6 ROM currently invokes
   `quickstart storage-guard` before pivot. A package update cannot rewrite
   that ROM: retain a compatibility dispatcher for such firmware or require a
   verified firmware upgrade before deleting it. Do not remove the old
   `/usr/libexec/quickstart-storage-guard` path from older firmware manifests
   merely to make a text search pass.
5. After all supported firmware paths have moved, remove the `storage-guard`
   dispatcher, hotplug handler and tests, obsolete standalone-binary build and
   deployment references, and stale package files. Keep historical fixtures
   only where they are explicitly testing migration from an older artifact.

## Release gates

- A cold boot with the new firmware proves managed root prepare/bind/verify,
  volume boot and recovery. A cold boot/rollback with every still-supported
  older firmware proves its compatibility path.
- Ordinary disk edits and queued add/remove events pass with the skip list and
  fence. Unknown DM and loop devices retain system automatic mounting; owned
  mappings are never mounted by the system path. Delayed remove after device
  number reuse never unmounts a replacement.
- Interrupted freeze/thaw and root snapshot jobs still recover when the HTTP
  backend exits. Check both process and descriptor lifetime.
- Installed scripts, package payload, firmware manifest and active boot hooks
  have no dependency on a removed entry point. Audit the real target image and
  upgraded device, not just source text. Only then delete the compatibility
  dispatcher and claim complete removal.
