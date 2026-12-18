#!/usr/bin/env python3
"""One real reset in the new partial-unlink test-firmware VM only."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import subprocess
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--candidate', type=Path, required=True)
    p.add_argument('--firmware', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    data, firmware = [json.loads(v.read_text()) for v in [a.data, a.firmware]]
    assert data['status'] == 'passed-reset-running-data' and data['lab'] == 'partial' and data['partialFiles']['count'] == 4096
    assert firmware['testFirmwareOnly'] is True and firmware['status'] == 'passed-offline-v4-partial-reset-test-artifact-only'
    root, boot = data['root'], data['bootId']
    assert root['firmwareId'] == firmware['firmwareId']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '24972'
    assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot]
    assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root
    m.create(boot)
    key = 'f4c-partial-root-reset-20261202-r' + str(a.attempt)
    task_id = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
    assert m.api('task-by-key/?key=' + key)['state'] == 'not-found'
    r = {'status': 'preparing-one-partial-reset-fixture', 'beforeBootId': boot, 'expectedTaskId': task_id, 'key': key, 'root': root, 'dataEvidence': str(a.data), 'firmwareId': firmware['firmwareId'], 'testFirmwareOnly': True, 'resetApplyCount': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    save()
    try:
        actual = m.api('sandbox/')['current']
        number = actual['root']['device']
        assert actual['kind'] == 'managed-lv' and actual['lvUuid'] == root['volume']['uuid'] and actual['uuid'] == root['volume']['fsUUID']
        dm_uuid = 'LVM-' + (root['pool']['vgUUID'] + root['volume']['uuid']).replace('-', '')
        assert m.remote('cat /sys/dev/block/' + number + '/dm/uuid').strip() == dm_uuid
        assert int(m.remote('find /root/qs-reset-partial-files -type f | wc -l').strip()) == 4096
        contents = '\n'.join([boot, task_id, dm_uuid]) + '\n'
        path = '/overlay/upper/etc/quickstart/storage/qs-reset-partial-fixture'
        m.remote('set -eu; test ! -e ' + path + '; test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json; (umask 077; set -C; printf %s ' + shlex.quote(contents) + ' > ' + path + '); sync')
        assert m.remote('cat ' + path) == contents and m.remote('stat -c %a:%u ' + path).strip() == '600:0'
        r['status'] = 'fixture-binds-exact-boot-task-and-kernel-root-device'
        save()
        subprocess.run(['python3', 'scripts/ops/storage-sandbox-reset-live.py', '--lab', 'partial', '--attempt', str(a.attempt), '--private-helper', a.private_helper, '--data', str(a.data), '--candidate', str(a.candidate), '--out', str(a.out / 'apply')], check=True)
        request = json.loads((a.out / 'apply/review.json').read_text())
        assert request['applyCount'] == 1 and request['expectedTaskId'] == task_id
        r['resetApplyCount'], r['status'] = 1, 'accepted-original-partial-reset-observe-only'
        save()
    except BaseException as exc:
        receipt = a.out / 'apply/review.json'
        if receipt.exists():
            r['resetApplyCount'] = json.loads(receipt.read_text())['applyCount']
        r['status'], r['error'] = 'stopped-preserve-original-partial-reset-key-and-volume', str(exc)
        save()
        raise
    print(json.dumps({'status': r['status'], 'taskId': task_id, 'resetApplyCount': r['resetApplyCount']}))


if __name__ == '__main__':
    main()
