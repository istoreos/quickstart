#!/usr/bin/env python3
"""Change/restore only exact owned C3 fstab bytes; never submit reset or reload mounts."""
import argparse
import base64
import hashlib
import importlib.util
import json
import os
import shlex
from pathlib import Path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--state', choices=['different', 'unknown', 'restore'], required=True)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    assert not args.out.exists()
    data = json.loads(args.data.read_text())
    assert data['status'] == 'passed-reset-running-data' and data['lab'] == 'c3'
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-c3-api-private.py')
    api = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(api)
    root = data['root']

    def fence():
        assert api.SSH[api.SSH.index('-p') + 1] == '25172'
        assert api.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', data['bootId']]
        current = json.loads(api.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        assert current == root
        assert api.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && test -f /etc/config/fstab && test ! -L /etc/config/fstab && echo fixture-only').strip() == 'fixture-only'

    fence()
    private = Path('/tmp/qs-c3-fstab-fixture-private.json')
    original = api.remote('cat /etc/config/fstab').encode()
    sha = lambda raw: hashlib.sha256(raw).hexdigest()
    if not private.exists():
        assert args.state == 'different' and sha(original) == data['fstabSHA256']
        fixture = {'rootTaskId': root['taskId'], 'bootId': data['bootId'], 'fstab': base64.b64encode(original).decode(), 'mode': api.remote('stat -c %a:%u:%g /etc/config/fstab').strip()}
        assert fixture['mode'] == '644:0:0'
        fd = os.open(private, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(fixture, f)
            f.flush()
            os.fsync(f.fileno())
    fixture = json.loads(private.read_text())
    assert fixture['rootTaskId'] == root['taskId'] and fixture['bootId'] == data['bootId']
    baseline = base64.b64decode(fixture['fstab'], validate=True)
    assert sha(baseline) == data['fstabSHA256']
    states = {'restore': baseline, 'different': baseline + b'\n# qs-c3-config-difference-fixture\n', 'unknown': baseline + b"\nconfig mount 'qs_c3_unclosed\n"}
    assert original in states.values(), 'unexpected config bytes: preserve current state'
    assert args.state == 'restore' or original == baseline, 'restore baseline before another negative fixture'
    controls = 'sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /mnt/f4c-before/f4c-peer /mnt/f4c-new/f4c-new-peer /root/qs-f4c-root-change'
    before = api.remote(controls)
    payload = states[args.state]
    args.out.write_text(json.dumps({'status': 'config-fixture-write-pending', 'state': args.state, 'bootId': data['bootId'], 'rootTaskId': root['taskId'], 'beforeSHA256': sha(original), 'expectedSHA256': sha(payload), 'resetApplyCount': 0, 'rebootRequests': 0}, indent=2) + '\n')
    fence()
    # Input is locally saved fixture bytes, quoted as one literal base64 value.
    api.remote('set -eu; printf %s ' + shlex.quote(base64.b64encode(payload).decode()) + ' | base64 -d > /etc/config/fstab; sync')
    assert api.remote('cat /etc/config/fstab').encode() == payload
    assert api.remote('stat -c %a:%u:%g /etc/config/fstab').strip() == fixture['mode']
    fence()
    assert api.remote(controls) == before
    status = api.api('sandbox/')
    assert status['state'] == 'running' and status['bootId'] == data['bootId'] and status['association']['taskId'] == root['taskId']
    expected = {'different': 'ROOT_RESET_MOUNT_CONFIG_CHANGED:', 'unknown': 'FSTAB_PENDING_UNKNOWN:', 'restore': ''}[args.state]
    if expected:
        allowed = ['FSTAB_PENDING_UNKNOWN:', 'ROOT_RESET_MOUNT_CONFIG_UNKNOWN:'] if args.state == 'unknown' else [expected]
        assert any(status['resetReason'].startswith(code) for code in allowed), status['resetReason']
    else:
        assert status['resetReason'] == ''
    report = {'status': 'passed-owned-c3-config-fixture-' + args.state, 'bootId': data['bootId'], 'rootTaskId': root['taskId'], 'beforeSHA256': sha(original), 'afterSHA256': sha(payload), 'baselineSHA256': sha(baseline), 'resetReason': status['resetReason'], 'controlAndDataUnchanged': True, 'resetApplyCount': 0, 'rebootRequests': 0, 'mountReloads': 0}
    args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'resetApplyCount': 0, 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
