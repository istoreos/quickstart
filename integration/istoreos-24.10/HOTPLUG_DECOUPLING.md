# Decouple firmware block hotplug from Quickstart

## Goal

The system-owned `10-mount` and the earlier iStoreOS port-mount path must not
execute `/usr/sbin/quickstart`, `quickstart storage-guard`, or the historical
`/usr/libexec/quickstart-storage-guard`. They read data published by Quickstart
and call only system-owned mount code. Quickstart still ships one executable;
its own boot, sandbox and recovery workers may run as separate processes.
Removing the internal `storage-guard` compatibility command or upgrading the
root-sandbox ROM is **not** an acceptance condition for this goal.

Quickstart does not install or replace either system-owned hotplug script.
This directory is a firmware integration reference. The current `10-mount` and
`hotplug-skip.patch` are v2 examples that still call Quickstart for dm/loop.
Do not mark them v3 by changing only their comment header.

## Task tree

- [x] Quickstart atomically publishes the temporary exact-`DEVNAME` skip list,
  queue-fence data and two stable VG UUID ownership lists. The v2 reference
  scripts use the skip list for ordinary disk edits.
- [x] Quickstart recognizes a future `quickstart-hotplug-policy-v3` marker
  without executing its hotplug guard probe. The v2 readiness path remains
  available while the old firmware scripts are installed.
- [ ] Firmware developer defines one system-owned classifier used by **both**
  `10-mount` and `09-blockmount`/`blockmount.sh`. The existing port-mount
  script runs before `10-mount` and currently knows only the temporary skip
  list; otherwise it can mount a device before the v2 guard sees the event.
- [ ] Keep the ordinary-disk skip and queue-fence behavior. For owned LVM
  `add`, match the compact VG UUID from the mapping identity to the published
  lists. For foreign LVM and other DM `add`, preserve native automatic mounting
  and pin/recheck the mapping before admitting it. A bare sysfs read followed
  by `block hotplug` is insufficient because `dm-N` can be reused.
- [ ] For Quickstart guest loop `add`, inspect the pinned loop status and its
  `quickstart-guest-<id>` label plus read-only/autoclear flags. Preserve native
  automatic mounting for other programs' loop devices. Do not persist
  `loopN` as an ownership key. Implement this in firmware/fstools or a
  system-owned helper; the shell hook stays short.
- [ ] Set the virtual-device `remove` rule. Recommended initial rule: neither
  DM nor loop `remove` goes through a name-only native unmount; each owner
  unmounts before destroying its device. If third-party automatic unmount is a
  product requirement, firmware must instead carry an event-time identity to
  its unmount operation. An absent sysfs node or reused `dm-N`/`loopN` must
  never authorize unmounting a replacement.
- [ ] Update the reference `10-mount`, `09-blockmount` and firmware patch to
  the reviewed system policy. Update Quickstart's v3 readiness check to verify
  the installed **combined** contract, including the port-mount path when it
  is enabled. Only then publish the v3 marker in the installed `10-mount`.
- [ ] On the disposable VM, test ordinary disk edit/fence, owned and foreign
  LVM adds, Quickstart guest and foreign loop adds, delayed removes after
  number reuse, and the port-mount-enabled path. Verify that the system mount
  scripts still work when Quickstart is stopped or absent. Cold-boot the
  resulting firmware image and check both scripts installed by their owners.

## Completion check

Inspect the *installed* `10-mount`, `09-blockmount`, `blockmount.sh` and any
system helper, as well as the reference patch. No system-owned mount path may
invoke a Quickstart command. The firmware's v3 marker must mean the entire
add/remove and port-mount behavior above passed, not only that one script was
edited. Quickstart's v3 readiness must accept that firmware contract without
executing a guard command. Internal boot/recovery commands and old ROM
compatibility may remain.
