# TEST FIRMWARE ONLY. Embedded into a new owned lab mount_root, never installed
# into a running appliance. The seven-file manifest binds the complete script.
# Stop the unchanged production guard only after durable writing and actual
# partial block I/O; do not add a fault flag to the production guard or API.
qs_interrupt_copy_fixture()
{
    local fixture=/overlay/upper/etc/quickstart/storage/f3h-interrupt-fixture
    local control=/overlay/upper/etc/quickstart/storage
    local intent=$control/root-restore.json
    if [ ! -e "$fixture" ]; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-INTERRUPT-20261201 ] || return 1
    [ "$(cat /sys/class/block/nvme0n1/device/serial)" = QS-M4-INTERRUPT-ROOT ] || return 1
    [ ! -L "$fixture" ] && [ "$(stat -c '%a:%u' "$fixture")" = 600:0 ] || return 1
    local before_boot restore_task point_id root_dm_uuid
    {
        IFS= read -r before_boot
        IFS= read -r restore_task
        IFS= read -r point_id
        IFS= read -r root_dm_uuid
    } < "$fixture"
    [ ${#before_boot} -eq 36 ] && [ ${#restore_task} -eq 64 ] && [ ${#point_id} -eq 32 ] && [ ${#root_dm_uuid} -eq 68 ] || return 1
    case "$before_boot:$restore_task:$point_id" in *[!a-f0-9:-]*) return 1;; esac
    case "$root_dm_uuid" in LVM-*[!A-Za-z0-9-]*|'') return 1;; LVM-*) ;; *) return 1;; esac
    local boot="$(cat /proc/sys/kernel/random/boot_id)"
    local memory_kib="$(awk '/^MemTotal:/ { print $2 }' /proc/meminfo)"
    case "$memory_kib" in ''|*[!0-9]*) return 1;; esac
    [ "$memory_kib" -gt 0 ] && [ "$memory_kib" -le 524288 ] || return 1
    [ "$boot" != "$before_boot" ] || return 1
    grep -Eq '"taskId"[[:space:]]*:[[:space:]]*"'"$restore_task"'"' "$intent" || return 1
    grep -Eq '"pointId"[[:space:]]*:[[:space:]]*"'"$point_id"'"' "$intent" || return 1
    # Subsequent boots exercise production's no-replay gate normally.
    if ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"requested"' "$intent"; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ ! -e "$control/f3h-interrupt-writing.json" ] && [ ! -e "$control/f3h-interrupt-kill.txt" ] || return 1
    /usr/libexec/quickstart-storage-guard root-sandbox-prepare &
    local guard_pid=$!
    local attempt=0 dm_uuid dm_directory changed_bytes written_sectors
    while [ "$attempt" -lt 420 ] && kill -0 "$guard_pid" 2>/dev/null; do
        attempt=$((attempt + 1))
        if grep -Eq '"phase"[[:space:]]*:[[:space:]]*"writing"' "$intent"; then
            changed_bytes="$(sed -n 's/.*"changedBytes":[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$intent")"
            case "$changed_bytes" in ''|*[!0-9]*) wait "$guard_pid"; return $?;; esac
            if [ "$changed_bytes" -ge 67108864 ]; then
                for dm_uuid in /sys/block/dm-*/dm/uuid; do
                    [ "$(cat "$dm_uuid")" = "$root_dm_uuid" ] || continue
                    dm_directory="${dm_uuid%/dm/uuid}"
                    written_sectors="$(awk '{ print $7 }' "$dm_directory/stat")"
                    # Even all RAM plus completed disk writes cannot contain
                    # the planned differences: buffered I/O is not completion.
                    if [ "$written_sectors" -ge 8192 ] && [ "$((written_sectors * 512 + memory_kib * 1024 + 8388608))" -lt "$changed_bytes" ]; then
                        kill -STOP "$guard_pid" || return 1
                        written_sectors="$(awk '{ print $7 }' "$dm_directory/stat")"
                        # The live root must still be the immutable base; never
                        # kill a guard after it has completed and mounted root.
                        if ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"writing"' "$intent" || grep -q ' /ext_overlay ' /proc/self/mountinfo || [ "$((written_sectors * 512 + memory_kib * 1024 + 8388608))" -ge "$changed_bytes" ]; then
                            kill -CONT "$guard_pid"
                            wait "$guard_pid"
                            return $?
                        fi
                        (
                            umask 077
                            set -C
                            cat "$intent" > "$control/f3h-interrupt-writing.json"
                            printf '%s\n%s\n%s\n%s\n%s\n%s\n%s\n' "$boot" "$restore_task" "$point_id" "$root_dm_uuid" "$written_sectors" "$changed_bytes" "$memory_kib" > "$control/f3h-interrupt-kill.txt"
                        ) || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                        sync
                        kill -KILL "$guard_pid" || return 1
                        wait "$guard_pid" 2>/dev/null
                        echo 'QS-F3H: production copy interrupted after durable intent and partial kernel block writes' >&2
                        return 1
                    fi
                done
            fi
        fi
        # Immutable BusyBox lacks fractional sleep support. One second is well
        # inside the >RAM partial-write window and avoids an early busy loop.
        sleep 1
    done
    # A missed injection is a failed fixture, never permission to kill a late
    # process, restore again, claim an interrupted copy, or mount a partial LV.
    wait "$guard_pid"
    return $?
}
