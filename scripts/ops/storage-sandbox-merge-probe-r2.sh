#!/bin/sh
# Native behavior probe only. Never targets the existing root or an API volume.
set -eu
qs_previous=/etc/quickstart/storage/m4f-merge-probe-r1
qs_dir=$qs_previous/continuation-r2
qs_vg=qs_m4f_merge_probe_r1
qs_disk=/dev/sdb
test "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-RESTORE-20261201
test "$(cat /proc/sys/kernel/random/boot_id)" = 55d915ce-7827-4d6e-ab0b-9630c20b3f8b
test "$(cat /sys/class/block/sdb/size)" = 524288
test "$(cat /sys/class/block/sdb/device/model | tr -d ' ')" = QEMUHARDDISK
test ! -e /sys/class/block/sdb/sdb1
test ! -e "$qs_dir" && test ! -L "$qs_dir"
test "$(cat "$qs_previous/owner")" = quickstart-disposable-merge-probe-r1
command -v flock >/dev/null
exec 9>>/overlay/upper/etc/quickstart/storage/tasks/writer.lock
flock -n 9
mkdir -m 700 "$qs_dir"
printf '%s\n' quickstart-disposable-merge-probe-r2 > "$qs_dir/owner"
mkdir -m 700 "$qs_dir/view"
export LVM_SUPPRESS_FD_WARNINGS=1
qs_config='devices { use_devicesfile=0 hints="none" } backup { backup=0 archive=0 } activation { monitoring=0 } global { use_lvmpolld=0 notify_dbus=0 }'
qs_lvm() { /sbin/lvm "$@" --devices "$qs_disk" --nohints --config "$qs_config"; }
qs_metadata() { qs_lvm lvs --reportformat json -o lv_name,lv_uuid,origin,origin_uuid,thin_id,lv_attr,lv_tags,vg_uuid "$qs_vg"; }
/sbin/lvm version > "$qs_dir/lvm-version.txt"
test "$(qs_lvm pvs --noheadings -o pv_uuid "$qs_disk" | tr -d '[:space:]')" = 1M15Af-gxiy-t025-6buP-AjZ6-mdFx-nRIHOU
test "$(qs_lvm vgs --noheadings -o vg_uuid "$qs_vg" | tr -d '[:space:]')" = 9WPYe5-Nq25-4OWD-Rgbe-BjRK-upfq-e1QWc3
test -z "$(qs_lvm lvs --noheadings -o lv_uuid "$qs_vg" | tr -d '[:space:]')"
qs_lvm lvcreate --yes --type thin-pool --size 64M --poolmetadatasize 16M --chunksize 64K --discards nopassdown --name pool "$qs_vg"
qs_lvm lvchange --errorwhenfull y "$qs_vg/pool"
qs_lvm lvcreate --yes --type thin --virtualsize 16M --thinpool pool --name origin "$qs_vg"
qs_origin=/dev/$qs_vg/origin
test -b "$qs_origin"
mkfs.ext4 -F "$qs_origin"
blkid "$qs_origin" > "$qs_dir/fs-before.txt"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-one > "$qs_dir/view/sentinel"
chmod 640 "$qs_dir/view/sentinel"
sync
umount "$qs_dir/view"
qs_lvm lvcreate --snapshot --permission r --activate n --setactivationskip y --name point_one "$qs_origin"
mount -t ext4 "$qs_origin" "$qs_dir/view"
printf '%s' version-two > "$qs_dir/view/sentinel"
printf '%s' second-point-only > "$qs_dir/view/second"
sync
umount "$qs_dir/view"
qs_lvm lvcreate --snapshot --permission r --activate n --setactivationskip y --name point_two "$qs_origin"
qs_metadata > "$qs_dir/metadata-before.json"
qs_lvm lvchange --activate n "$qs_origin"
qs_lvm lvconvert --merge --yes /dev/$qs_vg/point_one
qs_metadata > "$qs_dir/metadata-after.json"
qs_lvm lvchange --activate y --ignoreactivationskip "$qs_origin"
mount -t ext4 -o ro,noload "$qs_origin" "$qs_dir/view"
test "$(cat "$qs_dir/view/sentinel")" = version-one
test ! -e "$qs_dir/view/second"
sha256sum "$qs_dir/view/sentinel" > "$qs_dir/restored-file.txt"
stat -c '%a:%u:%g' "$qs_dir/view/sentinel" >> "$qs_dir/restored-file.txt"
umount "$qs_dir/view"
blkid "$qs_origin" > "$qs_dir/fs-after.txt"
qs_lvm lvchange --activate y --ignoreactivationskip /dev/$qs_vg/point_two
mount -t ext4 -o ro,noload /dev/$qs_vg/point_two "$qs_dir/view"
test "$(cat "$qs_dir/view/sentinel")" = version-two
test "$(cat "$qs_dir/view/second")" = second-point-only
sha256sum "$qs_dir/view/sentinel" "$qs_dir/view/second" > "$qs_dir/sibling-files.txt"
umount "$qs_dir/view"
qs_lvm lvchange --activate n /dev/$qs_vg/point_two
qs_metadata > "$qs_dir/metadata-final.json"
if qs_lvm lvconvert --test --merge --yes /dev/$qs_vg/point_two > "$qs_dir/sibling-merge-test.txt" 2>&1; then
 printf '0\n' > "$qs_dir/sibling-merge-test-exit"
else
 printf '%s\n' "$?" > "$qs_dir/sibling-merge-test-exit"
fi
printf 'native merge probe completed; dedicated PV/VG and files retained\n'
