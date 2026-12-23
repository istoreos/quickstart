# Storage hotplug skip list for iStoreOS 24.10

`hotplug-skip.patch` changes the two system-owned block hotplug scripts:

- `block-mount` (`fstools/files/mount.hotplug`, installed as `10-mount`)
- `istoreos-files` (`09-blockmount`)

Both scripts skip an `add` or `remove` event only when its complete kernel
`DEVNAME` is listed in `/run/quickstart/storage-hotplug-skip.list`. Quickstart
publishes that file atomically before editing a disk. Its `09-quickstart`
hotplug hook acknowledges a later block `change` event after earlier queued
events finish; Quickstart then removes the list. The system mount scripts do not execute Quickstart for ordinary disk
events. Device-mapper and loop events retain the existing guard until their
separate ownership policy is migrated.

Apply the patch to the `istoreos-24.10` firmware source before building the
`block-mount` and `istoreos-files` packages. The Quickstart backend checks
both installed scripts before admitting a storage editor task. Installing only
the Quickstart package does not update these system-owned files. The matching
Quickstart Beta package also needs the updated `09-quickstart` hook.
