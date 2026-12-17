#!/usr/bin/env python3
"""One exact reset apply in the NEW owned VM. Never retries an acceptance."""
import argparse
import hashlib
import importlib.util
import json
import os
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--lab', choices=['reset', 'config', 'partial'], default='reset')
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], default=1)
    p.add_argument('--candidate', type=Path, default=Path('docs/product/storage-production-20261130/M4/maintenance-reset/c2/candidate-artifacts-r2.json'))
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    data = json.loads(a.data.read_text())
    assert data['status'] == 'passed-reset-running-data'
    root, boot = data['root'], data['bootId']
    r = {'status': 'preflight-only', 'checks': [], 'applyCount': 0, 'beforeBootId': boot, 'root': root, 'dataEvidence': str(a.data)}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == (['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot] if a.lab in ['config', 'partial'] else ['QS-M4-RESET-20261201', 'QS-M4-RESET-ROOT    ', boot])

    def controls():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab; test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo maintenance-absent')

    try:
        fence()
        m.create(boot)
        status = m.api('sandbox/')
        check('actual running original root and reset capability', status['readState'] == 'fresh' and status['state'] == 'running' and status['resetReason'] == '' and status['association']['taskId'] == root['taskId'])
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        check('original source and both points unchanged before review', actual == root and json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords'])
        r['proofBefore'] = controls()
        until = time.monotonic() + 60
        while True:
            try:
                preview = m.api('sandbox/maintenance/plans/', {'action': 'reset', 'resourceId': 'lv:' + root['volume']['uuid']})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(1)
        parameters = preview['plan']['request']['parameters']
        check('signed plan binds original task LV filesystem boot and exact target', preview['action'] == 'reset' and preview['resourceId'] == 'lv:' + root['volume']['uuid'] and parameters['action'] == 'reset' and parameters['root'] == actual and parameters['beforeBootId'] == boot and preview['plan']['request']['targets'] == [{'id': preview['resourceId'], 'mode': 'maintain'}])
        binding = parameters['reset']
        if a.lab in ['config', 'partial']:
            check('signed mount configuration equals both verified views', binding['mountConfig'] == {'version': 1, 'sha256': data['fstabSHA256']} and data['fstabSHA256'] == data['baseFstabSHA256'])
        candidate = json.loads(a.candidate.read_text())
        check('bound base and management runtime qualified', binding['base']['firmwareId'] == root['firmwareId'] and binding['base']['baseUuid'] == root['baseUuid'] and len(binding['base']['digest']) == 64 and binding['runtime']['backendSHA256'] == candidate['backendSHA256'] and binding['runtime']['guardSHA256'] == candidate['guardSHA256'] and binding['runtime']['webSHA256'] == candidate['indexSHA256'])
        check('confirmed A impact and independent final confirmation', preview['confirmation'] == '重置沙箱并重启' and preview['impact'] == '清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。')
        check('review before final confirmation writes no control or task', controls() == r['proofBefore'])
        key = ('f4c-partial-root-reset-20261202-r' if a.lab == 'partial' else 'f4c-config-root-reset-20261201-r' if a.lab == 'config' else 'f4c-native-root-reset-20261201-r') + str(a.attempt)
        expected = hashlib.sha256(json.dumps(key, separators=(',', ':')).encode()).hexdigest()
        check('original key has no prior acceptance', m.api('task-by-key/?key=' + key)['state'] == 'not-found')
        r['key'], r['expectedTaskId'], r['resetBinding'] = key, expected, binding
        private = Path(('/tmp/qs-f4c-partial-root-reset-r' if a.lab == 'partial' else '/tmp/qs-f4c-config-root-reset-r' if a.lab == 'config' else '/tmp/qs-f4c-native-root-reset-r') + str(a.attempt) + '-plan-private.json')
        fd = os.open(private, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(preview, f, ensure_ascii=False)
            f.flush()
            os.fsync(f.fileno())
        fence()
        r['applyCount'], r['status'] = 1, 'acceptance-unknown-query-original-key-only'
        save()
        task = m.api('sandbox/maintenance/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        assert task['id'] == expected
        r['status'], r['responseDiscarded'] = 'response-discarded-query-original-key-only', True
        save()
    except BaseException as exc:
        r['error'], r['status'] = str(exc), 'stopped-preserve-original-task-root-and-points'
        save()
        raise
    print(json.dumps({'status': r['status'], 'taskId': expected, 'applyCount': r['applyCount'], 'checks': len(r['checks'])}))


if __name__ == '__main__':
    main()
