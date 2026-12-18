#!/usr/bin/env python3
"""One authorized readonly continuation of the original interrupted root task."""
import argparse
import hashlib
import importlib.util
import json
import re
import shlex
import subprocess
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    base = Path('docs/product/storage-production-20261130/M4/points')
    accepted = json.loads((base / 'root-interrupt-http-r3/review.json').read_text())
    prior = json.loads((base / 'root-interrupt-http-outcome-r3/review.json').read_text())
    assert prior['status'] == 'failed-preserve-original-partial-root-and-points' and len(prior['checks']) == 9
    boot, root, task_id = prior['bootId'], accepted['root'], accepted['expectedTaskId']
    report = {'status': 'authorized-readonly-continuation', 'checks': [], 'bootId': boot, 'taskId': task_id, 'restoreApplyPosts': 0, 'cleanupApplyPosts': 0, 'rebootRequests': 0, 'rootMountRequests': 0, 'priorEvidence': 'root-interrupt-http-outcome-r3/review.json'}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def state_proof():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + task_id + '.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /root/qs-f3-v2-anchor /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')

    try:
        check('same dedicated VM serial and original interrupted boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-INTERRUPT-20261201', 'QS-M4-INTERRUPT-ROOT', boot])
        status = m.api('sandbox/')
        check('actual base and failed original restore retained', status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['restoration']['taskId'] == task_id and status['restoration']['phase'] == 'interrupted' and status['restoration']['taskState'] == 'failed')
        check('point histories unchanged since nine original partial-copy checks', json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == prior['pointRecords'])
        registry = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json'))
        peer = next(v for v in registry['volumes'] if v['uuid'] == '1ZgVlf-3dHE-gKa7-JID3-qBLA-YCZF-LSjyoh')
        check('independent generic EXT4 UUID and original mount registration retained', peer['poolId'] == root['pool']['id'] and peer['purpose'] == 'generic' and peer['initialization'] == 'mount' and peer['mountPoint'] == '/mnt/f3h-independent' and peer['autoMount'] and peer['fsUUID'] == '63c9afb6-ac8d-4e0f-aea0-eaa752121725' and peer['fsUUID'] != root['volume']['fsUUID'])
        selected = next(r for r in prior['pointRecords']['records'] if r['point']['id'] == accepted['pointId'])
        report['proofBefore'] = state_proof()
        report['peer'] = peer
        # No LV activation is needed: selected immutable A is already active.
        # Its UUID differs from the partial origin, and it is block-readonly.
        variables = {'peer_uuid': peer['uuid'], 'peer_fs_uuid': peer['fsUUID'], 'snapshot_uuid': selected['snapshotUuid'], 'root_uuid': root['volume']['uuid'], 'vg_uuid': root['pool']['vgUUID']}
        assert all(re.fullmatch('[A-Za-z0-9-]{1,64}', value) for value in variables.values())
        script = '\n'.join(name + '=' + shlex.quote(value) for name, value in variables.items()) + '''
set -eu
peer_view=/tmp/qs-f3h-peer-readonly-extra1
snapshot_view=/tmp/qs-f3h-point-readonly-extra1
peer_node=/dev/qs-f3h-peer-readonly-extra1
snapshot_node=/dev/qs-f3h-point-readonly-extra1
for path in "$peer_view" "$snapshot_view" "$peer_node" "$snapshot_node"; do test ! -e "$path" && test ! -L "$path"; done
! grep -q ' /ext_overlay ' /proc/self/mountinfo
peer_mounted=0
snapshot_mounted=0
cleanup() {
    result=$?
    trap - EXIT
    if [ "$snapshot_mounted" = 1 ]; then umount "$snapshot_view" || exit 1; fi
    if [ "$peer_mounted" = 1 ]; then umount "$peer_view" || exit 1; fi
    for path in "$peer_node" "$snapshot_node"; do if [ -b "$path" ] && [ ! -L "$path" ]; then rm "$path"; fi; done
    for path in "$peer_view" "$snapshot_view"; do if [ -d "$path" ] && [ ! -L "$path" ]; then rmdir "$path"; fi; done
    exit "$result"
}
trap cleanup EXIT
node_for_uuid() {
    uuid=$1
    node=$2
    test "$uuid" != "$root_uuid"
    expected=LVM-$(printf %s "$vg_uuid$uuid" | tr -d '-')
    count=0
    for path in /sys/block/dm-*/dm/uuid; do
        if [ "$(cat "$path")" = "$expected" ]; then
            count=$((count + 1))
            numbers=$(cat "${path%/dm/uuid}/dev")
        fi
    done
    test "$count" = 1
    case "$numbers" in ''|*[!0-9:]*) exit 1;; esac
    test "$(cat /sys/dev/block/$numbers/dm/uuid)" = "$expected"
    mknod -m 600 "$node" b "${numbers%:*}" "${numbers#*:}"
}
node_for_uuid "$peer_uuid" "$peer_node"
peer_name=$(sed -n 's/^DEVNAME=//p' /sys/dev/block/$numbers/uevent)
case "$peer_name" in dm-[0-9]*) ;; *) exit 1;; esac
test "$(cat /sys/class/block/$peer_name/dm/uuid)" = "LVM-$(printf %s "$vg_uuid$peer_uuid" | tr -d '-')"
block info "/dev/$peer_name" | grep -Fq 'UUID="'"$peer_fs_uuid"'"'
node_for_uuid "$snapshot_uuid" "$snapshot_node"
test "$(cat /sys/dev/block/$numbers/ro)" = 1
mkdir -m 700 "$peer_view" "$snapshot_view"
mount -t ext4 -o ro,noload,nosuid,nodev,noexec "$peer_node" "$peer_view"
peer_mounted=1
mount -t ext4 -o ro,noload,nosuid,nodev,noexec "$snapshot_node" "$snapshot_view"
snapshot_mounted=1
echo PEER_HASH
sha256sum "$peer_view/f3h-independent"
echo PEER_MODE
stat -c %a:%u:%g "$peer_view/f3h-independent"
echo READONLY_MOUNTS
grep -E ' /tmp/qs-f3h-(peer|point)-readonly-extra1 ' /proc/self/mountinfo
echo SNAPSHOT_MOUNT_CONFIG
awk -v wanted="$peer_fs_uuid" '
function flush() { if (uuid == wanted) { printf "uuid=%s\\ntarget=%s\\nenabled=%s\\n", uuid, target, enabled; found++ } }
$1 == "config" { flush(); uuid=target=enabled=""; next }
$1 == "option" { value=$3; gsub(/[\\047\\042]/,"",value); if ($2 == "uuid") uuid=value; if ($2 == "target") target=value; if ($2 == "enabled") enabled=value }
END { flush(); if (found != 1) exit 1 }
' "$snapshot_view/upper/etc/config/fstab"
echo BASE_MOUNT_CONFIG
if grep -Fq "$peer_fs_uuid" /overlay/upper/etc/config/fstab; then echo present; else echo absent; fi
'''
        result = subprocess.run(m.SSH + ['sh -x -c ' + shlex.quote(script)], stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30)
        evidence = result.stdout.decode()
        (args.out / 'readonly-views.txt').write_text(evidence)
        (args.out / 'readonly-views-stderr.txt').write_text(result.stderr.decode())
        assert result.returncode == 0, 'readonly views command rejected; captured stdout/stderr, preserve original state'
        expected_hash = hashlib.sha256(b'independent-f3h-preserved').hexdigest()
        check('independent sentinel content and 640 root ownership preserved', 'PEER_HASH\n' + expected_hash + '  /tmp/qs-f3h-peer-readonly-extra1/f3h-independent\nPEER_MODE\n640:0:0' in evidence)
        mounts = [line for line in evidence.splitlines() if ' /tmp/qs-f3h-' in line and ' - ext4 ' in line]
        check('only independent LV and immutable selected snapshot read ro/noload', len(mounts) == 2 and all(' ro,' in line and 'norecovery' in line for line in mounts))
        check('mount configuration belongs to saved root state; fallback base lacks it', 'SNAPSHOT_MOUNT_CONFIG\nuuid=' + peer['fsUUID'] + '\ntarget=/mnt/f3h-independent\nenabled=1\nBASE_MOUNT_CONFIG\nabsent' in evidence)
        check('temporary views/nodes removed; partial root never mounted', m.remote('for p in /tmp/qs-f3h-peer-readonly-extra1 /tmp/qs-f3h-point-readonly-extra1 /dev/qs-f3h-peer-readonly-extra1 /dev/qs-f3h-point-readonly-extra1; do test ! -e "$p" && test ! -L "$p" || exit 1; done; if grep -q " /ext_overlay " /proc/self/mountinfo; then exit 1; fi; echo clean').strip() == 'clean')
        report['proofAfter'] = state_proof()
        check('readonly inspection leaves controls original tasks fstab anchor and ROM unchanged', report['proofAfter'] == report['proofBefore'])
        for kind in ['enable', 'resume']:
            try:
                m.api('sandbox/plans/', {'kind': kind, 'resourceId': 'lv:' + root['volume']['uuid']})
            except RuntimeError as exc:
                check(kind + ' cannot bypass original interrupted restore', 'ROOT_RESTORE_PENDING' in str(exc))
            else:
                raise AssertionError(kind + ' unexpectedly eligible')
        for _ in range(3):
            m.api('sandbox/')
            m.api('sandbox/points/')
            task = m.api('task-by-key/?key=' + accepted['key'])['task']
        check('only original failed task observed; no result replay', task['id'] == task_id and task['state'] == 'failed' and task['response'] == prior['response'] and state_proof() == report['proofBefore'])
        # Keep the first nine native checks and their failure report immutable.
        # This continuation provides a new complete proof for the browser gate.
        combined = {**prior, 'status': 'passed-real-partial-root-copy-and-base-fallback-no-replay', 'checks': prior['checks'] + report['checks'], 'continuation': str(args.out / 'review.json'), 'independentFileSHA256': expected_hash, 'independentMountConfig': 'present in original snapshot; absent in fallback base; no repair requested'}
        combined['priorError'] = combined.pop('error', '')
        (args.out / 'outcome.json').write_text(json.dumps(combined, ensure_ascii=False, indent=2) + '\n')
        report['status'] = 'passed-authorized-readonly-partial-root-continuation'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-partial-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'restoreApplyPosts': 0, 'rootMountRequests': 0}))


if __name__ == '__main__':
    main()
