#!/bin/sh
# Run on the authorized VM after uploading the DS03 lab and matching guard.
# Keep its existing production helper/hook paired when the isolated test ends.
set -eu
editor_backup=$(mktemp -d /tmp/quickstart-editor-guard.XXXXXX)
cp -p /usr/libexec/quickstart-storage-guard "$editor_backup/guard"
cp -p /etc/hotplug.d/block/10-mount "$editor_backup/hook"
restore_editor_guard() {
    cp -p "$editor_backup/guard" /usr/libexec/quickstart-storage-guard.ds03-restore
    mv /usr/libexec/quickstart-storage-guard.ds03-restore /usr/libexec/quickstart-storage-guard
    cp -p "$editor_backup/hook" /etc/hotplug.d/block/10-mount.ds03-restore
    mv /etc/hotplug.d/block/10-mount.ds03-restore /etc/hotplug.d/block/10-mount
}
trap restore_editor_guard EXIT HUP INT TERM
cp /tmp/quickstart-storage-guard-ds03 /usr/libexec/quickstart-storage-guard.ds03-new
chmod 0755 /usr/libexec/quickstart-storage-guard.ds03-new
mv /usr/libexec/quickstart-storage-guard.ds03-new /usr/libexec/quickstart-storage-guard
cp /tmp/quickstart-storage-hook-ds03 /etc/hotplug.d/block/10-mount.ds03-new
chmod 0644 /etc/hotplug.d/block/10-mount.ds03-new
mv /etc/hotplug.d/block/10-mount.ds03-new /etc/hotplug.d/block/10-mount
/tmp/quickstart-storage-editor-lab apply
