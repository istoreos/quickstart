#!/usr/bin/env python3
"""Read-only paired-runtime and protected-state checks on the maintenance VM."""
import argparse
import importlib.util
import json
from pathlib import Path


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--candidate', type=Path, required=True)
    p.add_argument('--phase', choices=['running', 'stopped'], required=True)
    p.add_argument('--compare', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    root, candidate = json.loads(a.data.read_text())['root'], json.loads(a.candidate.read_text())
    report = {'status': 'read-only', 'phase': a.phase, 'checks': [], 'applyCount': 0, 'rebootRequests': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    try:
        identity = m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines()
        check('exact dedicated VM and full twenty-byte source serial', identity[:2] == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    '])
        report['bootId'] = identity[2]
        status = m.api('sandbox/')
        check('actual current root and original stable owner', status['readState'] == 'fresh' and status['state'] == a.phase and status['association']['taskId'] == root['taskId'] and status['association']['resourceId'] == 'lv:' + root['volume']['uuid'] and status['current']['kind'] == ('managed-lv' if a.phase == 'running' else 'base') and status['current']['uuid'] == (root['volume']['fsUUID'] if a.phase == 'running' else root['baseUuid']))
        report['runtimeProof'] = m.remote('sha256sum /usr/sbin/quickstart /usr/libexec/quickstart-storage-guard /www/luci-static/quickstart/index.js')
        check('installed runtime matches this exact candidate in current root view', [s.split()[0] for s in report['runtimeProof'].splitlines()] == [candidate['backendSHA256'], candidate['guardSHA256'], candidate['indexSHA256']])
        controls = 'sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /mnt/f4a-independent/f4a-peer /root/qs-f4a-root-data /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard'
        if a.phase == 'running':
            controls += '; sha256sum /root/qs-f4a-root-link; stat -c %i:%h:%a:%u:%g /ext_overlay/upper/root/qs-f4a-root-data /ext_overlay/upper/root/qs-f4a-root-link'
        report['protectedProof'] = m.remote(controls)
        if a.compare:
            before = json.loads(a.compare.read_text())
            check('deployment preserved same boot controls original tasks point history files and native hard links', before['status'] == 'passed-readonly-paired-runtime-state' and before['phase'] == a.phase and before['bootId'] == report['bootId'] and before['protectedProof'] == report['protectedProof'])
        report['status'] = 'passed-readonly-paired-runtime-state'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-no-mutation', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'phase': a.phase, 'applyCount': 0}))


if __name__ == '__main__':
    main()
