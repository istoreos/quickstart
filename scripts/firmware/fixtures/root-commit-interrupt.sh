# TEST FIRMWARE ONLY. The immutable seven-file manifest binds this wrapper.
# Kill only its own guard child, in a new fenced VM, after actual partial effect.
qs_interrupt_commit_fixture()
{
    local control=/overlay/upper/etc/quickstart/storage
    local fixture=$control/qs-commit-fault-fixture
    local intent=$control/root-maintenance.json
    local stage=/tmp/extroot/overlay
    if [ ! -e "$fixture" ]; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-COMMIT-20261201 ] || return 1
    [ "$(cat /sys/class/block/nvme0n1/device/serial)" = "QS-M4-COMMIT-ROOT   " ] || return 1
    [ ! -L "$fixture" ] && [ "$(stat -c '%a:%u' "$fixture")" = 600:0 ] || return 1
    local before_boot commit_task root_dm_uuid mode
    {
        IFS= read -r before_boot
        IFS= read -r commit_task
        IFS= read -r root_dm_uuid
        IFS= read -r mode
    } < "$fixture"
    [ ${#before_boot} -eq 36 ] && [ ${#commit_task} -eq 64 ] && [ ${#root_dm_uuid} -eq 68 ] || return 1
    case "$before_boot:$commit_task" in *[!a-f0-9:-]*) return 1;; esac
    case "$root_dm_uuid" in LVM-*[!A-Za-z0-9-]*|'') return 1;; LVM-*) ;; *) return 1;; esac
    case "$mode" in base|clear) ;; *) return 1;; esac
    local boot="$(cat /proc/sys/kernel/random/boot_id)"
    [ "$boot" != "$before_boot" ] || return 1
    grep -Eq '"taskId"[[:space:]]*:[[:space:]]*"'"$commit_task"'"' "$intent" || return 1
    grep -Eq '"action"[[:space:]]*:[[:space:]]*"commit"' "$intent" || return 1
    # A later ordinary boot invokes only the unchanged no-replay decision.
    if ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"requested"' "$intent"; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ ! -e "$control/qs-commit-fault-intent.json" ] && [ ! -e "$control/qs-commit-fault-kill.txt" ] || return 1
    /usr/libexec/quickstart-storage-guard root-sandbox-prepare &
    local guard_pid=$!
    local attempt=0 phase changed present n leaf number current_fs stopped child_start child_parent killed_exit own_stat own_pid started now ignored
    # $$ remains the outer script PID in a file-invoked subshell. Read the
    # actual shell PID with a builtin redirection, without spawning a helper.
    IFS= read -r own_stat < /proc/self/stat
    own_pid="${own_stat%% *}"
    case "$own_pid" in ''|*[!0-9]*) return 1;; esac
    # The immutable pre-root BusyBox has neither fractional sleep/read timeout
    # nor usleep. Bound this TEST-ONLY polling by the kernel monotonic clock,
    # rather than exhausting an iteration budget while staging is still busy.
    IFS=' ' read -r started ignored < /proc/uptime
    started=${started%%.*}
    while [ "$attempt" -lt 200000 ] && kill -0 "$guard_pid" 2>/dev/null; do
        IFS=' ' read -r now ignored < /proc/uptime
        now=${now%%.*}
        [ $((now - started)) -lt 120 ] || break
        attempt=$((attempt + 1))
        phase=writing
        [ "$mode" = base ] || phase=clearing
        changed=; present=
        if grep -Eq '"phase"[[:space:]]*:[[:space:]]*"'"$phase"'"' "$intent"; then
            if [ "$mode" = base ]; then
                if [ "$(cat /overlay/upper/000-qs-commit-fault-000000 2>/dev/null)" = qs-commit-base-new ] && [ "$(cat /overlay/upper/000-qs-commit-fault-000511 2>/dev/null)" = qs-commit-base-old ]; then
                    changed=000-qs-commit-fault-000000
                    present=000-qs-commit-fault-000511
                fi
            else
                n=0
                while [ "$n" -lt 4096 ]; do
                    leaf="$(printf 'f%06d' "$n")"
                    if [ -e "$stage/upper/root/qs-commit-partial-files/$leaf" ]; then present=$leaf; else changed=$leaf; fi
                    n=$((n + 64))
                done
            fi
            if [ -n "$present" ] && [ -n "$changed" ]; then
                kill -STOP "$guard_pid" || return 1
                n=0; stopped=
                while [ "$n" -lt 100 ]; do
                    stopped="$(sed -n 's/^.*) \([A-Z]\) .*/\1/p' /proc/"$guard_pid"/stat)"
                    [ "$stopped" != T ] || break
                    n=$((n + 1))
                done
                child_parent="$(sed -n 's/^PPid:[[:space:]]*//p' /proc/"$guard_pid"/status)"
                child_start="$(sed 's/^.*) //' /proc/"$guard_pid"/stat | awk '{print $20}')"
                (
                    umask 077; set -C
                    printf '%s\n%s\n%s\n%s\n%s\n%s\n' "$guard_pid" "$own_pid" "$child_parent" "$stopped" "$child_start" "$phase" > "$control/qs-commit-fault-stop-candidate.txt"
                ) || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                if [ "$stopped" != T ] || [ "$child_parent" != "$own_pid" ] || [ -z "$child_start" ]; then
                    kill -CONT "$guard_pid"
                    wait "$guard_pid"
                    return $?
                fi
                number="$(awk '$5=="/tmp/extroot/overlay" { print $3 }' /proc/self/mountinfo)"
                current_fs="$(stat -f -c %t /)"
                case "$number" in ''|*[!0-9:]*) kill -CONT "$guard_pid"; wait "$guard_pid"; return $?;; esac
                if [ "$current_fs" != 73717368 ] || [ "$(cat /sys/dev/block/"$number"/dm/uuid)" != "$root_dm_uuid" ] || ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"'"$phase"'"' "$intent"; then
                    kill -CONT "$guard_pid"
                    wait "$guard_pid"
                    return $?
                fi
                if [ "$mode" = base ]; then
                    [ "$(cat /overlay/upper/"$changed")" = qs-commit-base-new ] && [ "$(cat /overlay/upper/"$present")" = qs-commit-base-old ] || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                else
                    grep -q '"resultBase"' "$intent" && [ -e "$stage/upper/root/qs-commit-partial-files/$present" ] && [ ! -e "$stage/upper/root/qs-commit-partial-files/$changed" ] || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                fi
                (
                    umask 077
                    set -C
                    cat "$intent" > "$control/qs-commit-fault-intent.json"
                    printf '%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n' "$boot" "$commit_task" "$mode" "$root_dm_uuid" "$number" "$phase" "$changed" "$present" "$guard_pid" "$child_start" "$child_parent" > "$control/qs-commit-fault-kill.txt"
                ) || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                sync
                kill -KILL "$guard_pid" || return 1
                killed_exit=0
                wait "$guard_pid" 2>/dev/null || killed_exit=$?
                (umask 077; set -C; printf '%s\n' "$killed_exit" > "$control/qs-commit-fault-exit.txt") || return 1
                # Unmount the already-existing stage normally. Never mount,
                # repair or activate the retained partial root afterwards.
                umount "$stage" || return 1
                [ "$killed_exit" = 137 ] || return 1
                echo "QS-COMMIT-FAULT: production guard killed after durable $phase and actual partial $mode effect" >&2
                return 1
            fi
        fi
    done
    # A missed injection is a failed test, never permission for a late kill.
    wait "$guard_pid"
    return $?
}
