# TEST FIRMWARE ONLY: the seven-file manifest binds this wrapper. No production
# guard flag/API is added. Kill only this child after durable writing plus one
# actually deleted and one actually retained owned fixture file.
qs_interrupt_reset_fixture()
{
    local control=/overlay/upper/etc/quickstart/storage
    local fixture=$control/qs-reset-partial-fixture
    local intent=$control/root-maintenance.json
    local stage=/tmp/extroot/overlay
    if [ ! -e "$fixture" ]; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-CONFIG-20261201 ] || return 1
    [ "$(cat /sys/class/block/nvme0n1/device/serial)" = "QS-M4-CONFIG-ROOT   " ] || return 1
    [ ! -L "$fixture" ] && [ "$(stat -c '%a:%u' "$fixture")" = 600:0 ] || return 1
    local before_boot reset_task root_dm_uuid
    {
        IFS= read -r before_boot
        IFS= read -r reset_task
        IFS= read -r root_dm_uuid
    } < "$fixture"
    [ ${#before_boot} -eq 36 ] && [ ${#reset_task} -eq 64 ] && [ ${#root_dm_uuid} -eq 68 ] || return 1
    case "$before_boot:$reset_task" in *[!a-f0-9:-]*) return 1;; esac
    case "$root_dm_uuid" in LVM-*[!A-Za-z0-9-]*|'') return 1;; LVM-*) ;; *) return 1;; esac
    local boot="$(cat /proc/sys/kernel/random/boot_id)"
    [ "$boot" != "$before_boot" ] || return 1
    grep -Eq '"taskId"[[:space:]]*:[[:space:]]*"'"$reset_task"'"' "$intent" || return 1
    # Later boots run the unchanged no-replay decision, never a second kill.
    if ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"requested"' "$intent"; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ ! -e "$control/qs-reset-partial-writing.json" ] && [ ! -e "$control/qs-reset-partial-kill.txt" ] || return 1
    /usr/libexec/quickstart-storage-guard root-sandbox-prepare &
    local guard_pid=$!
    local attempt=0 n leaf present deleted number current_fs objects
    while [ "$attempt" -lt 420 ] && kill -0 "$guard_pid" 2>/dev/null; do
        attempt=$((attempt + 1))
        if grep -Eq '"phase"[[:space:]]*:[[:space:]]*"writing"' "$intent"; then
            present=; deleted=; n=0
            # stat via test does not retain source FDs during the guard's own
            # busy/consumer checks. Sample 64 known regular leaf names.
            while [ "$n" -lt 4096 ]; do
                leaf="$(printf 'f%06d' "$n")"
                if [ -e "$stage/upper/root/qs-reset-partial-files/$leaf" ]; then present=$leaf; else deleted=$leaf; fi
                n=$((n + 64))
            done
            if [ -n "$present" ] && [ -n "$deleted" ]; then
                kill -STOP "$guard_pid" || return 1
                number="$(awk '$5=="/tmp/extroot/overlay" { print $3 }' /proc/self/mountinfo)"
                current_fs="$(stat -f -c %t /)"
                objects="$(sed -n 's/.*"objects":[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$intent")"
                case "$number:$objects" in *[!0-9:]*) kill -CONT "$guard_pid"; wait "$guard_pid"; return $?;; esac
                if [ "$current_fs" != 73717368 ] || [ -z "$number" ] || [ -z "$objects" ] || [ "$objects" -lt 4096 ] || [ "$(cat /sys/dev/block/"$number"/dm/uuid)" != "$root_dm_uuid" ] || ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"writing"' "$intent" || [ ! -e "$stage/upper/root/qs-reset-partial-files/$present" ] || [ -e "$stage/upper/root/qs-reset-partial-files/$deleted" ]; then
                    kill -CONT "$guard_pid"
                    wait "$guard_pid"
                    return $?
                fi
                (
                    umask 077
                    set -C
                    cat "$intent" > "$control/qs-reset-partial-writing.json"
                    printf '%s\n%s\n%s\n%s\n%s\n%s\n%s\n' "$boot" "$reset_task" "$root_dm_uuid" "$number" "$objects" "$deleted" "$present" > "$control/qs-reset-partial-kill.txt"
                ) || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                sync
                kill -KILL "$guard_pid" || return 1
                wait "$guard_pid" 2>/dev/null
                # Clean up the already existing Stage mount normally. Do not
                # mount/recover a partial root or ask another guard to resume.
                umount "$stage" || return 1
                echo 'QS-RESET-PARTIAL: unchanged production guard killed after durable writing and actual partial unlink' >&2
                return 1
            fi
        fi
        sleep 1
    done
    # A missed injection is a failed fixture, not permission for a late kill.
    wait "$guard_pid"
    return $?
}
