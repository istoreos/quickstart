#!/usr/bin/env python3
"""Native tri-state DTO/signature/response checks, never apply the resulting plans."""
import importlib.util
import json
from pathlib import Path
import sys

OUT = Path('docs/product/storage-production-20261130/ui-coverage-20261205/installed-r1')
BOOT = 'b343c440-695c-4e00-8bde-789d1a87aaa3'


def main():
    assert sys.argv[1:] in [['r1'], ['r2'], ['r3']]
    result_path = OUT / ('mount-policy-wire-' + sys.argv[1] + '.json')
    assert not result_path.exists(), 'preserve earlier round evidence'
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    r = {'status': 'running', 'storageApplyCount': 0, 'rebootRequests': 0,
         'scope': 'native editor read-only plans; no filesystem or fstab write', 'checks': [], 'operations': []}

    def save():
        result_path.write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    try:
        inventory = m.api('inventory/')
        disk = next(x for x in inventory['resources'] if x['currentPath'] == '/dev/sdb' and x['kind'] == 'disk')
        part = next(x for x in inventory['resources'] if x['currentPath'] == '/dev/sdb1' and x['kind'] == 'partition')
        assert disk['id'] in part['parents'] and disk['identity']['scope'] == 'boot' and not disk['identity'].get('serial')
        for policy in [False, True, None]:
            mode = 'omitted' if policy is None else str(policy).lower()
            inspected = m.api('editor/inspect/', {'diskId': disk['id']})
            assert inspected.get('ready') and not inspected.get('unmount')
            draft = {'id': 'readonly-policy-' + mode, 'kind': 'format', 'resourceId': part['id'], 'purpose': 'files'}
            if policy is not None:
                draft['autoMount'] = policy
            preview = m.api('editor/plans/', {'ready': inspected['ready'], 'operations': [draft]})
            op = preview['operations'][0]
            signed = preview['plan']['request']['parameters']['operations'][0]
            assert len(preview['operations']) == 1 and op['original']['id'] == part['id']
            assert op['expectedPath'] == '/dev/sdb1' and op['mountPoint'].startswith('/mnt/')
            assert op['autoMount'] is policy if policy is not None else 'autoMount' not in op
            assert signed['autoMount'] is policy if policy is not None else 'autoMount' not in signed
            assert signed['original']['id'] == part['id'] and signed['mountPoint'] == op['mountPoint']
            assert isinstance(op['bounds']['start'], str) and isinstance(op['bounds']['end'], str)
            assert preview['plan']['signature'] and preview['plan']['request']['action'] == 'ordinary-editor-layout'
            r['checks'] += [mode + ': accepted by installed YAML/model transport and original planner',
                            mode + ': selected policy bound in signature and explicit response operation',
                            mode + ': original target, backend /mnt directory and decimal sector bounds preserved']
            r['operations'].append({'mode': mode, 'resourceId': part['id'], 'mountPoint': op['mountPoint'],
                                    'bounds': op['bounds'], 'policyPresent': 'autoMount' in op,
                                    'autoMount': op.get('autoMount'), 'expiresAt': preview['plan']['expiresAt']})
            save()
        r['status'] = 'passed-native-tristate-mount-policy-plans-only'
        save()
    except BaseException as error:
        r.update(status='stopped-readonly-policy-wire-check', error=str(error))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
