#!/bin/sh /etc/rc.common
# Dedicated v2 VM fixture only. A read-only selected-snapshot consumer starts
# after immutable root preparation and before quickstart (START=92).
START=91
STOP=9

start() {
    [ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-RESTORE-V2-20261201 ] || return 1
    [ "$(cat /sys/class/block/nvme0n1/device/serial)" = QS-M4-RESTORE-V2-ROO ] || return 1
    fixture=/overlay/upper/etc/quickstart/storage/f3g-cleanup-blocker-fixture
    [ -f "$fixture" ] && [ ! -L "$fixture" ] || return 1
    [ "$(stat -c '%a:%u' "$fixture")" = 600:0 ] || return 1
    {
        IFS= read -r before_boot
        IFS= read -r restore_task
        IFS= read -r point_id
        IFS= read -r snapshot_uuid
    } < "$fixture"
    [ ${#before_boot} -eq 36 ] && [ ${#restore_task} -eq 64 ] && [ ${#point_id} -eq 32 ] || return 1
    case "$before_boot:$restore_task:$point_id" in *[!a-f0-9:-]*) return 1;; esac
    case "$snapshot_uuid" in ''|*[!A-Za-z0-9-]*) return 1;; esac
    [ ${#snapshot_uuid} -le 64 ] || return 1
    boot="$(cat /proc/sys/kernel/random/boot_id)"
    [ "$boot" != "$before_boot" ] || return 0
    intent=/overlay/upper/etc/quickstart/storage/root-restore.json
    grep -Eq '"taskId"[[:space:]]*:[[:space:]]*"'"$restore_task"'"' "$intent" || return 1
    grep -Eq '"pointId"[[:space:]]*:[[:space:]]*"'"$point_id"'"' "$intent" || return 1
    grep -Eq '"phase"[[:space:]]*:[[:space:]]*"copied"' "$intent" || return 1
    vg=qs_a3873bb662cf706db9fca3f2
    vg_uuid=kcg5sp-v5iC-n4t8-9cAz-lgvu-IC5e-FlDF3b
    origin_uuid=syuK1e-E38R-fQkE-FldB-7P34-5vYv-p5A9O2
    point_name=qs_point_$point_id
    runtime=/tmp/qs-f3g-cleanup-blocker-lvm
    [ ! -e "$runtime" ] && mkdir -m 700 "$runtime" || return 1
    cat > "$runtime/lvm.conf" <<'EOF'
devices { use_devicesfile=0 hints="none" }
backup { backup=0 archive=0 }
global { locking_dir="/tmp/lock/lvm" use_lvmpolld=0 notify_dbus=0 thin_check_executable="/rom/usr/sbin/thin_check" }
activation { monitoring=0 }
log { syslog=0 journal=[] }
EOF
    chmod 600 "$runtime/lvm.conf"
    actual="$(LVM_SYSTEM_DIR="$runtime" LVM_SUPPRESS_FD_WARNINGS=1 /rom/lib/libc.so --library-path /rom/lib:/rom/usr/lib /rom/sbin/lvm lvs --noheadings --separator '|' -o lv_uuid,vg_uuid,origin_uuid,lv_attr --devices /dev/nvme0n1 --nohints "$vg/$point_name" | tr -d ' ')" || return 1
    case "$actual" in "$snapshot_uuid|$vg_uuid|$origin_uuid|Vr"*) ;; *) return 1;; esac
    LVM_SYSTEM_DIR="$runtime" LVM_SUPPRESS_FD_WARNINGS=1 /rom/lib/libc.so --library-path /rom/lib:/rom/usr/lib /rom/sbin/lvm lvchange -ay --ignoreactivationskip --select "lv_uuid=$snapshot_uuid&&vg_uuid=$vg_uuid" --devices /dev/nvme0n1 --nohints "$vg" || return 1
    # Early boot has not necessarily created udev's /dev/VG/name link yet.
    # Bind a private node to the exact kernel mapping, including its LVM UUID.
    numbers="$(LVM_SYSTEM_DIR="$runtime" LVM_SUPPRESS_FD_WARNINGS=1 /rom/lib/libc.so --library-path /rom/lib:/rom/usr/lib /rom/sbin/lvm lvs --noheadings --separator ':' -o lv_kernel_major,lv_kernel_minor --devices /dev/nvme0n1 --nohints "$vg/$point_name" | tr -d ' ')" || return 1
    case "$numbers" in ''|*[!0-9:]*) return 1;; esac
    major="${numbers%:*}"
    minor="${numbers#*:}"
    expected_dm="LVM-$(printf %s "$vg_uuid$snapshot_uuid" | tr -d '-')"
    [ "$(cat "/sys/dev/block/$major:$minor/dm/uuid")" = "$expected_dm" ] || return 1
    rm "$runtime/lvm.conf" && rmdir "$runtime" || return 1
    target=/tmp/qs-f3g-cleanup-blocker
    [ ! -e "$target" ] || return 1
    mkdir -m 700 "$target" || return 1
    node=/dev/qs-f3g-cleanup-blocker-device
    [ ! -e "$node" ] && mknod -m 600 "$node" b "$major" "$minor" || return 1
    mount -t ext4 -o ro,noload "$node" "$target" || return 1
    (set -C; printf '%s\n%s\n%s\n' "$boot" "$restore_task" "$point_id" > /tmp/qs-f3g-cleanup-blocker.ready)
}
