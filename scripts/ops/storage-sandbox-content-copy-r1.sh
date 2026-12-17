#!/bin/sh
# Test-only same Go content primitive, fixed disposable disk; no root/API restore.
set -eu
qs_dir=/overlay/upper/etc/quickstart/storage/m4f-content-copy-r1
qs_vg=qs_m4f_merge_probe_r1
qs_disk=/dev/sdb
qs_binary=/tmp/qs-m4f-content-copy-r1/lvm.test
test "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-RESTORE-20261201
test "$(cat /proc/sys/kernel/random/boot_id)" = 55d915ce-7827-4d6e-ab0b-9630c20b3f8b
test "$(cat /sys/class/block/sdb/size)" = 524288
test "$(cat /sys/class/block/sdb/device/model | tr -d ' ')" = QEMUHARDDISK
test ! -e /sys/class/block/sdb/sdb1
test ! -e "$qs_dir" && test ! -L "$qs_dir"
test -x "$qs_binary" && test ! -L "$qs_binary"
exec 9>>/overlay/upper/etc/quickstart/storage/tasks/writer.lock
flock -n 9
qs_config='devices { use_devicesfile=0 hints="none" } backup { backup=0 archive=0 } activation { monitoring=0 } global { use_lvmpolld=0 notify_dbus=0 }'
export LVM_SUPPRESS_FD_WARNINGS=1
qs_lvm() { /sbin/lvm "$@" --devices "$qs_disk" --nohints --config "$qs_config"; }
qs_metadata() { qs_lvm lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_attr,lv_size,vg_uuid "$qs_vg"; }
test "$(qs_lvm pvs --noheadings -o pv_uuid "$qs_disk" | awk '{print $1}')" = 1M15Af-gxiy-t025-6buP-AjZ6-mdFx-nRIHOU
test "$(qs_lvm vgs --noheadings -o vg_uuid "$qs_vg" | awk '{print $1}')" = 9WPYe5-Nq25-4OWD-Rgbe-BjRK-upfq-e1QWc3
test "$(qs_lvm lvs --noheadings -o lv_uuid "$qs_vg/pool" | awk '{print $1}')" = L3oKuZ-BUWc-30zy-c9Cr-ZfWe-aJc4-VbQPpn
test -z "$(qs_lvm lvs --noheadings -o lv_name "$qs_vg" | awk '$1 ~ /^copy_/ {print $1}')"
mkdir -m 700 "$qs_dir"
printf '%s\n' quickstart-disposable-content-copy-r1 > "$qs_dir/owner"
mkdir -m 700 "$qs_dir/view"
qs_lvm lvcreate --yes --type thin --virtualsize 16M --thinpool pool --name copy_origin_r1 "$qs_vg"
qs_origin=/dev/$qs_vg/copy_origin_r1
mkfs.ext4 -F "$qs_origin"
blkid "$qs_origin" > "$qs_dir/fs-before.txt"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-a > "$qs_dir/view/sentinel"
chmod 640 "$qs_dir/view/sentinel"
ln "$qs_dir/view/sentinel" "$qs_dir/view/hardlink"
sync
umount "$qs_dir/view"
qs_lvm lvcreate --snapshot --permission r --activate n --setactivationskip y --name copy_point_a_r1 "$qs_origin"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-b > "$qs_dir/view/sentinel"
printf '%s' only-in-b > "$qs_dir/view/second"
sync
umount "$qs_dir/view"
qs_lvm lvcreate --snapshot --permission r --activate n --setactivationskip y --name copy_point_b_r1 "$qs_origin"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-c > "$qs_dir/view/sentinel"
printf '%s' only-in-c > "$qs_dir/view/third"
sync
umount "$qs_dir/view"
qs_lvm lvchange --activate y --ignoreactivationskip "$qs_vg/copy_point_a_r1"
qs_lvm lvchange --activate y --ignoreactivationskip "$qs_vg/copy_point_b_r1"
qs_metadata > "$qs_dir/metadata-before.json"
sha256sum /dev/$qs_vg/copy_point_a_r1 /dev/$qs_vg/copy_point_b_r1 > "$qs_dir/sources-before.txt"
QS_ROOT_CONTENT_NATIVE=first "$qs_binary" -test.run '^TestNativeRootContentCopy$' -test.v > "$qs_dir/first.log" 2>&1
mount -t ext4 -o ro,noload "$qs_origin" "$qs_dir/view"
test "$(cat "$qs_dir/view/sentinel")" = version-a
test ! -e "$qs_dir/view/second" && test ! -e "$qs_dir/view/third"
test "$(stat -c '%a:%u:%g' "$qs_dir/view/sentinel")" = 640:0:0
test "$(stat -c '%i' "$qs_dir/view/sentinel")" = "$(stat -c '%i' "$qs_dir/view/hardlink")"
sha256sum "$qs_dir/view/sentinel" > "$qs_dir/restored-a-file.txt"
stat -c '%a:%u:%g:%h' "$qs_dir/view/sentinel" >> "$qs_dir/restored-a-file.txt"
umount "$qs_dir/view"
qs_metadata > "$qs_dir/metadata-after-first.json"
QS_ROOT_CONTENT_NATIVE=second "$qs_binary" -test.run '^TestNativeRootContentCopy$' -test.v > "$qs_dir/second.log" 2>&1
mount -t ext4 -o ro,noload "$qs_origin" "$qs_dir/view"
test "$(cat "$qs_dir/view/sentinel")" = version-b
test "$(cat "$qs_dir/view/second")" = only-in-b
test ! -e "$qs_dir/view/third"
sha256sum "$qs_dir/view/sentinel" "$qs_dir/view/second" > "$qs_dir/restored-b-file.txt"
umount "$qs_dir/view"
qs_metadata > "$qs_dir/metadata-after-second.json"
blkid "$qs_origin" > "$qs_dir/fs-after.txt"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-c > "$qs_dir/view/sentinel"
dd if=/dev/zero of="$qs_dir/view/payload" bs=1M count=4
sync
umount "$qs_dir/view"
QS_ROOT_CONTENT_NATIVE=interrupt "$qs_binary" -test.run '^TestNativeRootContentCopy$' -test.v > "$qs_dir/interrupt.log" 2>&1
# Do not mount or replay the partially restored test origin.
qs_metadata > "$qs_dir/metadata-final.json"
sha256sum /dev/$qs_vg/copy_point_a_r1 /dev/$qs_vg/copy_point_b_r1 > "$qs_dir/sources-after.txt"
cmp "$qs_dir/sources-before.txt" "$qs_dir/sources-after.txt"
printf 'content probe complete: two verified copies; interruption retained; no partial origin mount or replay\n'
