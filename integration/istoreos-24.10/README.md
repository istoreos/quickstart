# Storage hotplug skip list for iStoreOS 24.10

`hotplug-skip.patch` changes the two system-owned block hotplug scripts. The
resulting files are also shown here as `10-mount` and `09-blockmount`:

- `block-mount` (`fstools/files/mount.hotplug`, installed as `10-mount`)
- `istoreos-files` (`09-blockmount`)

Both scripts skip an `add` or `remove` event only when its complete kernel
`DEVNAME` is listed in `/run/quickstart/storage-hotplug-skip.list`. Quickstart
publishes that file atomically before editing a disk. The system's `10-mount`
script acknowledges a later block `change` event, after earlier queued events
finish; Quickstart then removes the list. The normal disk mount path reads
only the file and does not execute Quickstart. Device-mapper and loop events
retain the existing guard until their separate ownership policy is migrated.

This patch is an integration demo for firmware developers. Apply its design to
the `istoreos-24.10` firmware source before building the `block-mount` and
`istoreos-files` packages. The Quickstart backend checks the installed system
scripts' contract markers before admitting a storage editor task. Quickstart
does not install or replace these system-owned files. Its package's
`09-quickstart` hook is unchanged.

The goal, task tree and acceptance checks for decoupling system hotplug from
Quickstart are in [HOTPLUG_DECOUPLING.md](HOTPLUG_DECOUPLING.md).

The `change` acknowledgment is a queue barrier. It matches a fresh kernel
`SEQNUM` and a one-time token in `/run/quickstart/storage-hotplug-fence.request`,
then writes the token to `/run/quickstart/storage-hotplug-fence.ack`. The mount
script does not acquire an editor lock. Keep this branch before the normal
`add`/`remove` handling so delayed remove events finish before the list is
cleared.

## Device-mapper ownership

`dm-N` is a recyclable kernel number, not a volume identity. The volume
modules atomically publish compact VG UUIDs to two root-owned files:
`/etc/quickstart/storage/hotplug-owned-vgs.system.list` and
`/etc/quickstart/storage/hotplug-owned-vgs.hostapp.list`. The separate files
prevent one owner from erasing the other's registration. Quickstart refreshes
them on ownership changes and startup; its ordinary package does not install
the firmware script. For an `add` event, the reference `10-mount` reads
`/sys/class/block/dm-N/dm/uuid` and skips native mounting when its VG UUID is
listed. Unknown mappings still pass through the existing guard, which pins
the device before native mounting. Do not put `dm-N` in a persistent list.

A `remove` event can arrive after its sysfs identity disappears or the number
is reused. The current guard suppresses DM removes for this reason. A firmware
policy must define how third-party mapping owners unmount before removal or
carry an event-time identity through the system event path before the guard
can be removed. This patch leaves `remove` handling unchanged.
