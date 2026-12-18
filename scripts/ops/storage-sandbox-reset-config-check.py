#!/usr/bin/env python3
"""Bounded config-negative fixtures only on the new owned v4 root VM.

The test restores its own fixture bytes between cases. The product must never
rewrite a mismatched config. Config contents and signed plans stay private.
"""
import argparse
import base64
import hashlib
import importlib.util
import json
import os
import re
import shlex
import time
from pathlib import Path


def confirmation_refused(task):
    # Execution keeps a stable generic task summary. The owning step contains
    # the specific failure; accepting arbitrary failed tasks would be unsafe.
    steps = task.get('steps', [])
    return task.get('state') == 'failed' and len(steps) == 2 and steps[0].get('state') == 'failed' and steps[0].get('error', '').partition(':')[0] == 'ROOT_RESET_MOUNT_CONFIG_CHANGED' and steps[1].get('state') == 'not-run'


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    p.add_argument('--resume', type=Path, help='explicitly authorized continuation of the preserved invalid-syntax fixture')
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    data = json.loads(a.data.read_text())
    assert data['status'] == 'passed-reset-running-data' and data['lab'] == 'config' and data['mountScene'] == 'same'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    root, boot = data['root'], data['bootId']
    r = {'status': 'running-config-negative-fixtures', 'checks': [], 'cases': [], 'applyCount': 0, 'bootId': boot}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot]

    def proof():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /root/qs-f4c-root-change /root/qs-f4c-root-link /mnt/f4c-before/f4c-peer /mnt/f4c-new/f4c-new-peer; stat -c %i:%h:%a:%u:%g /root/qs-f4c-root-change /mnt/f4c-before/f4c-peer /mnt/f4c-new/f4c-new-peer; test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo no-maintenance')

    def tasks():
        return m.remote('ls /overlay/upper/etc/quickstart/storage/tasks/*.json')

    def write(raw, mode='600'):
        fence()
        m.remote('set -eu; test -f /etc/config/fstab; test ! -L /etc/config/fstab; printf %s ' + shlex.quote(base64.b64encode(raw).decode()) + ' | base64 -d > /etc/config/fstab; chmod ' + mode + ' /etc/config/fstab; sync')

    def plan():
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api('sandbox/maintenance/plans/', {'action': 'reset', 'resourceId': 'lv:' + root['volume']['uuid']})
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(1)

    fence()
    m.create(boot)
    private = Path('/tmp/qs-f4c-config-fstab-r' + str(a.attempt) + '-original-private.bin')
    completed = []
    if a.resume:
        previous = json.loads(a.resume.read_text())
        assert previous['status'] == 'stopped-preserve-negative-fixture' and previous['applyCount'] == 0 and previous['bootId'] == boot
        assert previous['error'] == 'invalid-syntax capability closes with reason'
        completed = [v['case'] for v in previous['cases']]
        assert completed == ['enabled', 'target', 'global', 'unknown-option', 'comment']
        fd = os.open(private, os.O_RDONLY | os.O_NOFOLLOW)
        with os.fdopen(fd, 'rb') as f:
            assert os.fstat(f.fileno()).st_mode & 0o777 == 0o600
            original = f.read(256 * 1024 + 1)
        assert hashlib.sha256(original).hexdigest() == data['fstabSHA256']
        assert m.remote('sha256sum /etc/config/fstab').split()[0] == hashlib.sha256(b"config mount 'unterminated\n").hexdigest()
        assert m.remote('stat -c %a:%u:%g /etc/config/fstab').strip() == '600:0:0'
        # The running config originally inherited these same base bytes/mode.
        assert m.remote('sha256sum /overlay/upper/etc/config/fstab').split()[0] == data['fstabSHA256']
        assert m.remote('stat -c %a:%u:%g /overlay/upper/etc/config/fstab').strip() == '644:0:0'
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords']
        assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json')) == data['registry']
        mode = '644'
        before_restore = proof()
        r['previousEvidence'], r['previousCompletedCases'] = str(a.resume), completed
        r['fixtureRestore'] = {'state': 'authorized-test-fixture-only', 'originalSHA256': data['fstabSHA256'], 'originalMode': mode}
        save()
        write(original, mode)
        check('authorized fixture restoration preserves root points registry and data', proof() == before_restore)
        r['fixtureRestore']['state'] = 'restored-and-verified'
        save()
    else:
        original = m.remote('cat /etc/config/fstab').encode()
        assert hashlib.sha256(original).hexdigest() == data['fstabSHA256']
        mode = m.remote('stat -c %a /etc/config/fstab').strip()
        assert mode in ['600', '644']
        fd = os.open(private, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, 'wb') as f:
            f.write(original)
            f.flush()
            os.fsync(f.fileno())
    before, task_list = proof(), tasks()
    try:
        preview = plan()
        check('same-config positive plan binds full digest', preview['plan']['request']['parameters']['reset']['mountConfig'] == {'version': 1, 'sha256': data['fstabSHA256']})
        disabled, n = re.subn(rb"(option\s+enabled\s+)'?1'?", rb"\g<1>'0'", original, count=1)
        assert n == 1, 'expected one enabled fixture mount'
        cases = [
            ('enabled', disabled, '600', 'ROOT_RESET_MOUNT_CONFIG_CHANGED'),
            ('target', original.replace(b'/mnt/f4c-before', b'/mnt/f4c-different'), '600', 'ROOT_RESET_MOUNT_CONFIG_CHANGED'),
            ('global', original + b"\nconfig global 'qs_test_global'\n option auto_mount '0'\n", '600', 'ROOT_RESET_MOUNT_CONFIG_CHANGED'),
            ('unknown-option', original + b"\nconfig mount 'qs_test_unknown'\n option future_option 'fixture-value'\n", '600', 'ROOT_RESET_MOUNT_CONFIG_CHANGED'),
            ('comment', original + b'\n# fixture comparison must not infer equivalence\n', '600', 'ROOT_RESET_MOUNT_CONFIG_CHANGED'),
            ('invalid-syntax', b"config mount 'unterminated\n", '600', ('ROOT_RESET_MOUNT_CONFIG_UNKNOWN', 'FSTAB_PENDING_UNKNOWN')),
            ('empty', b'', '600', 'ROOT_RESET_MOUNT_CONFIG_UNKNOWN'),
            ('untrusted-mode', original, '666', 'ROOT_RESET_MOUNT_CONFIG_UNKNOWN'),
        ]
        for name, raw, fixture_mode, code in cases:
            if name in completed:
                continue
            expected = (code,) if isinstance(code, str) else code
            assert raw != original or fixture_mode != mode
            write(raw, fixture_mode)
            status = m.api('sandbox/')
            actual_reason = status['resetReason']
            check(name + ' capability closes with reason', actual_reason.partition(':')[0] in expected)
            try:
                plan()
            except RuntimeError as exc:
                rejection = str(exc)
                check(name + ' preflight refuses', rejection.partition(':')[0] in expected)
            else:
                raise AssertionError(name + ' incorrectly accepted')
            check(name + ' no task reboot root data or point change', proof() == before and tasks() == task_list and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot)
            check(name + ' product leaves config as supplied', m.remote('sha256sum /etc/config/fstab').split()[0] == hashlib.sha256(raw).hexdigest() and m.remote('stat -c %a /etc/config/fstab').strip() == fixture_mode)
            r['cases'].append({'case': name, 'reason': actual_reason.partition(':')[0], 'preflightReason': rejection.partition(':')[0], 'preflightAccepted': False, 'tasksCreated': 0})
            save()
            write(original, mode)
        # Confirmation was obtained before this fixture change. One admission
        # can create a failed task, but must not arm, reboot or delete anything.
        preview = plan()
        write(original.replace(b'/mnt/f4c-before', b'/mnt/f4c-different'))
        key = 'f4c-config-changed-after-confirmation-20261201-r' + str(a.attempt)
        check('confirmation race original key absent', m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        r['applyCount'] = 1
        r['key'] = key
        save()
        task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': key})
        until = time.monotonic() + 90
        while task['state'] in ['queued', 'running'] and time.monotonic() < until:
            time.sleep(1)
            task = m.api('task-by-key/?key=' + key)['task']
        r['taskId'], r['taskState'], r['steps'] = task['id'], task['state'], task['steps']
        check('after-confirmation change stops original task before arm', confirmation_refused(task) and proof() == before and m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot)
        check('original key returns same failure', m.api('task-by-key/?key=' + key)['task']['id'] == task['id'])
        write(original, mode)
        check('test fixture restored same config and data', proof() == before and m.remote('sha256sum /etc/config/fstab').split()[0] == data['fstabSHA256'])
        r['status'] = 'passed-config-negative-preflight-and-confirmation'
        save()
    except BaseException as exc:
        # Preserve the failed fixture for diagnosis; never infer a safe repair.
        r['status'], r['error'] = 'stopped-preserve-negative-fixture', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'applyCount': r['applyCount']}))


if __name__ == '__main__':
    main()
