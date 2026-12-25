#!/usr/bin/env python3
"""Observe only the accepted release on the owned maintenance VM."""
import argparse
import importlib.util
import json
import time
from pathlib import Path


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    r = json.loads(a.request.read_text())
    assert r['applyCount'] == 1 and r['expectedTaskId'] and r['action'] == 'release'
    root, boot = r['root'], r['beforeBootId']
    assert root['taskId'] == '096b09f9b3ea8e626f44a6b4e6dfc34f25bf2c7d6e4f15c0cf4b0f3014311747'
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    report = {'status': 'observing-original-release', 'checks': [], 'applyCount': 0,
              'rebootRequests': 0, 'taskId': r['expectedTaskId'], 'bootId': boot}

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, condition):
        assert condition, name
        report['checks'].append(name)
        save()

    def identity(v):
        return {lv['lv_uuid']: {k: lv[k] for k in ['origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in v['report'] for lv in group['lv']}

    try:
        check('exact dedicated VM/source and unchanged actual kernel boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', boot])
        deadline = time.monotonic() + 90
        while True:
            found = m.api('task-by-key/?key=' + r['key'])
            assert found['state'] == 'found' and found['task']['id'] == r['expectedTaskId']
            task = found['task']
            if task['state'] in ['succeeded', 'failed', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original release remains unknown; do not apply again')
            time.sleep(1)
        report['task'] = {k: task[k] for k in ['id', 'state', 'steps', 'response', 'error'] if k in task}
        expected = {'action': 'release', 'state': 'off', 'bootId': boot, 'rootTaskId': root['taskId'], 'resourceId': 'lv:' + root['volume']['uuid'], 'fsUuid': root['volume']['fsUUID']}
        check('original key returns the one successful exact release result without a reboot step', task['state'] == 'succeeded' and task['response'] == expected and all('重启' not in step['name'] for step in task['steps']))
        check('only fixed root control is absent; absence alone was not used to infer success', m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip() == 'absent')
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-maintenance.json'))
        report['intent'] = intent
        check('independent original intent binds the verified exit and same-boot release', intent['taskId'] == task['id'] and intent['action'] == 'release' and intent['phase'] == 'done' and intent['beforeBootId'] == boot and intent['observedBootId'] == boot and task['plan']['request']['parameters']['exitTaskId'] == r['exitTaskId'])
        status = m.api('sandbox/')
        report['sandboxStatus'] = status
        check('fresh actual base has no sandbox association and retains original release history', status['readState'] == 'fresh' and status['state'] == 'off' and status['association'] is None and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['maintenance']['taskId'] == task['id'] and status['maintenance']['exitTaskId'] == r['exitTaskId'])
        report['protectedProof'] = m.remote(r['protectedProofCommand'])
        check('volume registry original enable/exit tasks all point histories fstab base/independent files and ROM unchanged', report['protectedProof'] == r['protectedProofBefore'])
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + root['pool']['vgName']))
        report['nativeMetadata'] = metadata
        check('all LV UUIDs thin IDs size origin VG and pool metadata identities preserved', identity(metadata) == identity(r['nativeMetadataBefore']))
        origin = next(lv for group in metadata['report'] for lv in group['lv'] if lv['lv_uuid'] == root['volume']['uuid'])
        number = origin['lv_kernel_major'] + ':' + origin['lv_kernel_minor']
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        check('released filesystem was not mounted or formatted by release', not any(line.split()[2] == number for line in mounts.splitlines()) and m.remote('blkid -s UUID -o value /dev/' + root['pool']['vgName'] + '/' + root['volume']['name']).strip() == root['volume']['fsUUID'])
        inventory = m.api('inventory/?refresh=1')
        resources = [v for v in inventory['resources'] if v['id'] == 'lv:' + root['volume']['uuid'] or v['kind'] == 'filesystem' and v['parents'] == ['lv:' + root['volume']['uuid']]]
        report['releasedResources'] = resources
        check('fresh inventory releases only completed original sandbox reservation for ordinary EXT4 handling', len(resources) == 2 and all(not v['protected'] and not v.get('details', {}).get('rootSandboxClaim') and not v.get('details', {}).get('rootMaintenanceTask') and not any(c['id'].startswith(('app:sandbox:', 'sandbox:')) for c in v.get('consumers', [])) for v in resources))
        check('same boot remains after all readbacks; no reboot requested', m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot)
        report['status'] = 'passed-real-release-original-ext4-history-and-independent-data-retained'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-release-and-data', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'taskId': report['taskId'], 'applyCount': 0}))


if __name__ == '__main__':
    main()
