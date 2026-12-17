#!/usr/bin/env python3
"""Read-only reproduction: automatic free-range name must pass native preflight.

Never calls any apply/unmount/format endpoint. Signed material stays in memory.
"""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import secrets


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.parent.mkdir(parents=True, exist_ok=True)
    args.out.mkdir()
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
    assert boot == '7ac53dfb-fadd-44f2-812d-a7cd822284e0'
    m.create(boot)
    before = m.remote('sha256sum /etc/quickstart/storage/tasks/*.json /etc/config/fstab\ncat /proc/self/mountinfo')
    report = {'status': 'running', 'bootId': boot, 'scope': 'read-only automatic mount naming and editor preflight; no apply',
              'storageApplies': 0, 'unmounts': 0, 'formats': 0, 'checks': []}
    try:
        inventory = m.api('inventory/?refresh=1')
        disk = next(x for x in inventory['resources'] if x['kind'] == 'disk' and x['currentPath'] == '/dev/sdb')
        target = max((x for x in inventory['resources'] if x['kind'] == 'unallocated-range' and disk['id'] in x['parents']),
                     key=lambda x: int(x['capacity']['blockBytes']))
        name = m.api('editor/mount-point/', {'resourceId': target['id']})['mountPoint']
        report.update(target={'disk': disk['currentPath'], 'rangeId': target['id'], 'bytes': target['capacity']['blockBytes']}, recommended=name)
        ready = m.api('editor/inspect/', {'diskId': disk['id'], 'rangeId': target['id']})
        assert ready.get('ready'), 'scope needs unmount; never perform it from this diagnostic'
        # The range is already native/aligned; 128 MiB minimises the proposed plan.
        sector = int(target['extent']['logicalSectorBytes'])
        start = (int(target['extent']['startSector'])*sector+4194303)//4194304*4194304//sector
        preview = m.api('editor/plans/', {'ready': ready['ready'], 'operations': [{'id': secrets.token_hex(16), 'kind': 'create',
                        'startSector': str(start), 'bytes': '134217728', 'alignmentMiB': 4,
                        'purpose': 'files', 'mountPoint': name}]})
        assert len(preview['operations']) == 1 and preview['operations'][0]['mountPoint'] == name
        report['checks'].append('automatic recommended path passes the same native editor preflight as the homepage')
        report['status'] = 'passed-automatic-range-mount-preflight'
    except Exception as e:
        report.update(status='failed-user-MOUNT_TARGET_BUSY-reproduction', error=type(e).__name__+': '+str(e))
        raise
    finally:
        after = m.remote('sha256sum /etc/quickstart/storage/tasks/*.json /etc/config/fstab\ncat /proc/self/mountinfo')
        report['tasksFstabAndMountsUnchanged'] = before == after
        report['preservedSHA256'] = hashlib.sha256(after.encode()).hexdigest()
        (args.out/'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2)+'\n')
        print(json.dumps({k: report.get(k) for k in ['status', 'recommended', 'error', 'storageApplies', 'tasksFstabAndMountsUnchanged']}, ensure_ascii=False))
        assert before == after, 'diagnostic must not mutate tasks/configuration/mounts'


if __name__ == '__main__':
    main()
