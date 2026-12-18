#!/usr/bin/env python3
"""Observe only an accepted maintenance task and the actual new root."""
import argparse
import hashlib
import importlib.util
import json
import re
import shlex
import time
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--request', type=Path, required=True)
    parser.add_argument('--data', type=Path, help='explicit dedicated-fixture configuration correction evidence; observation only')
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    request = json.loads(args.request.read_text())
    assert request['applyCount'] == 1 and request.get('expectedTaskId')
    data = json.loads(Path(request['dataEvidence']).read_text())
    if args.data:
        corrected = json.loads(args.data.read_text())
        proof = json.loads(Path(corrected['fixtureConfigurationEvidence']).read_text())
        assert proof['status'] == 'passed-dedicated-fixture-stale-reference-disabled-only'
        assert all(corrected[k] == data[k] for k in ['root', 'pointRecords', 'fileProof'])
        before, after = data['controlProof'].splitlines(), corrected['controlProof'].splitlines()
        assert len(before) == len(after) == 6 and all(before[i] == after[i] for i in [0, 1, 2, 4, 5])
        assert before[3].split()[0] == proof['beforeSHA256'] and after[3].split()[0] == proof['afterSHA256']
        data = corrected
    root, task_id, action = request['root'], request['expectedTaskId'], request['action']
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    report = {'status': 'observing-original-task-only', 'checks': [], 'taskId': task_id, 'action': action, 'applyCount': 0, 'rebootRequests': 0}
    if args.data:
        report['fixtureConfigurationDataEvidence'] = str(args.data)

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        report['checks'].append(name)
        save()

    def metadata_identity(value):
        return {lv['lv_uuid']: {k: lv[k] for k in ['origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in value['report'] for lv in group['lv']}

    try:
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}',boot) and boot != request['beforeBootId']:
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('no actual new boot; preserve original task and never repeat reboot')
            time.sleep(2)
        report['bootId'] = boot
        check('dedicated source and actual new kernel boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    '])
        m.create(boot)
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == task_id
            task = found['task']
            if task['state'] in ['failed', 'succeeded', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original maintenance not reconciled; do not resubmit')
            time.sleep(1)
        report['taskState'], report['taskSteps'], report['response'] = task['state'], task['steps'], task.get('response')
        check('original key reconciles original successful maintenance only', task['state'] == 'succeeded' and task['response']['action'] == action and task['response']['rootTaskId'] == root['taskId'] and task['response']['bootId'] == boot and task['response']['fsUuid'] == root['volume']['fsUUID'])
        status = m.api('sandbox/')
        expected = 'stopped' if action == 'exit' else 'running'
        check('actual expected root agrees with response and independent status', status['readState'] == 'fresh' and status['state'] == expected and task['response']['state'] == expected and status['current']['kind'] == ('base' if action == 'exit' else 'managed-lv') and status['current']['uuid'] == (root['baseUuid'] if action == 'exit' else root['volume']['fsUUID']))
        actual = json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        report['root'] = actual
        check('original sandbox owner LV FS pool firmware and initial boot retained', all(actual[k] == root[k] for k in ['taskId', 'pool', 'volume', 'beforeBootId', 'firmwareId', 'baseUuid']) and actual['observedBootId'] == boot and actual['phase'] == ('exited' if action == 'exit' else 'active'))
        mounts = m.remote('cat /proc/self/mountinfo')
        (args.out / 'mountinfo.txt').write_text(mounts)
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
        report['nativeMetadata'] = metadata
        origin = next(lv for group in metadata['report'] for lv in group['lv'] if lv['lv_uuid'] == root['volume']['uuid'])
        number = origin['lv_kernel_major'] + ':' + origin['lv_kernel_minor']
        mount_paths = [line.split()[4] for line in mounts.splitlines() if line.split()[2] == number]
        check('original root mount released or actually resumed at the system path', mount_paths == ([] if action == 'exit' else ['/ext_overlay']))
        check('all LV UUID thin IDs origin links sizes and VG identities preserved', metadata_identity(metadata) == metadata_identity(request['nativeMetadataBefore']))
        check('all original point records retained', json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == data['pointRecords'])
        # The original raw-file hash is carried in controlProof; JSON re-encoding
        # is never used to compare the journal's physical bytes.
        proof = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')
        report['controlProof'] = proof
        check('point and volume journals original enable history fstab and ROM unchanged', proof == data['controlProof'])
        report['independentFileProof'] = m.remote('sha256sum /mnt/f4a-independent/f4a-peer; stat -c %a:%u:%g /mnt/f4a-independent/f4a-peer')
        check('independent data content permissions and ownership preserved in either root view', report['independentFileProof'].splitlines()[0].split()[0] == hashlib.sha256(b'f4a-independent-preserved').hexdigest() and report['independentFileProof'].splitlines()[1] == '640:0:0')
        check('current root file proves base view or original retained LV data', m.remote('sha256sum /root/qs-f4a-root-data').split()[0] == hashlib.sha256(b'f4a-base-copy' if action == 'exit' else b'f4a-running-preserved').hexdigest())
        if action == 'reenter':
            report['fileProof'] = m.remote('sha256sum /root/qs-f4a-root-data /root/qs-f4a-root-link /mnt/f4a-independent/f4a-peer; stat -c %i:%h:%a:%u:%g /ext_overlay/upper/root/qs-f4a-root-data /ext_overlay/upper/root/qs-f4a-root-link')
            check('original files hard links native inodes permissions and ownership preserved', report['fileProof'] == data['fileProof'])
        intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-maintenance.json'))
        report['intent'] = intent
        check('external intent records only this verified result', intent['taskId'] == task_id and intent['phase'] == 'done' and intent['observedBootId'] == boot and intent['root']['taskId'] == root['taskId'])
        check('no restore reset commit or filesystem initialization task was executed', all(not any(word in step['name'] for word in ['格式化', '初始化', '恢复点内容', '回写', '重置']) for step in task['steps']) and m.remote('test ! -e /overlay/upper/etc/quickstart/storage/root-restore.json && echo absent').strip() == 'absent')
        report['status'] = 'passed-real-maintenance-' + action + '-original-root-retained'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-maintenance-task-root-and-points', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'taskId': task_id, 'applyCount': 0, 'bootId': boot}))


if __name__ == '__main__':
    main()
