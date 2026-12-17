#!/usr/bin/env python3
"""Keep a mounted neighbor while replacing one test partition, then verify boot."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['prepare-reboot', 'after-boot'], required=True)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--batch', type=Path, required=True)
    p.add_argument('--preparation', type=Path)
    p.add_argument('--browser', type=Path)
    p.add_argument('--deployment', type=Path, required=True)
    p.add_argument('--previous', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    batch, deployment = [json.loads(v.read_text()) for v in [a.batch, a.deployment]]
    browser = json.loads(a.browser.read_text()) if a.browser else {}
    assert batch['status'] == 'passed-real-128-partition-gpt-ext4-readback'
    assert not browser or browser['status'] == 'passed' and browser['nativeDisk'] and browser['vmSSHPort'] == deployment['sshPort'] and browser['finalLayoutApplyCount'] == 1 and browser['appliedPartitionCount'] == 13
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(deployment['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'checking-gpt-retention', 'phase': a.phase, 'checks': [], 'acceptances': [], 'rebootRequests': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M5-GPT-20261202'
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo unassociated').strip() == 'unassociated'

    def inventory():
        snapshot = m.api('inventory/?refresh=1')
        for key, size in [('serial:QS-M5-GPT-BATCH', '8589934592'), ('serial:QS-M5-GPT-UI', '2147483648')]:
            disks = [v for v in snapshot['resources'] if v['kind'] == 'disk' and v['identity']['key'] == key]
            assert len(disks) == 1 and disks[0]['identity']['reliable'] and disks[0]['capacity']['blockBytes'] == size
        return snapshot

    def part(snapshot, number):
        return next(v for v in snapshot['resources'] if v['kind'] == 'partition' and deployment['batchDisk']['id'] in v['parents'] and v['details']['partitionNumber'] == str(number))

    def filesystem(snapshot, resource):
        return next(v for v in snapshot['resources'] if v['kind'] == 'filesystem' and resource['id'] in v['parents'])

    ids = [batch['taskId'], *[v['id'] for v in browser.get('tasks', [])]]
    if batch.get('originalHistoryProof'):
        ids.append('205eb254b86dcab5f5f5e5b350630c2352544c568fa7127500dfec8296bf61ee')
    if a.preparation:
        preparation = json.loads(a.preparation.read_text())
        assert preparation['status'] == 'passed-copied-fixture-release-through-eight-existing-tasks' and all(v['state'] == 'succeeded' for v in preparation['acceptances'])
        ids += [v['taskId'] for v in preparation['acceptances']]
    assert ids and all(re.fullmatch('[a-f0-9]{64}', v) for v in ids)

    def history():
        return m.remote('sha256sum ' + ' '.join('/overlay/upper/etc/quickstart/storage/tasks/' + v + '.json' for v in ids))

    def controls():
        return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')

    def submit(endpoint, preview, key, label):
        assert m.api('task-by-key/?key=' + key)['state'] == 'not-found'
        expected = hashlib.sha256(json.dumps(key).encode()).hexdigest()
        receipt = {'key': key, 'taskId': expected, 'label': label, 'state': 'acceptance-unknown'}
        r['acceptances'].append(receipt)
        save()  # One durable receipt before each authorized final request.
        task = m.api(endpoint, {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': key})
        assert task['id'] == expected
        deadline = time.monotonic() + 900
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'query original key; never resubmit'
            time.sleep(2)
            task = m.api('task-by-key/?key=' + key)['task']
        receipt.update(state=task['state'], steps=task['steps'], error=task.get('error'))
        save()
        assert task['state'] == 'succeeded', label + ': ' + str(task.get('error'))
        return task

    try:
        if a.phase == 'after-boot':
            prior = json.loads(a.previous.read_text())
            deadline = time.monotonic() + 180
            while True:
                try:
                    current = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                    if len(current) == 36 and current != prior['beforeBootId']:
                        break
                except RuntimeError:
                    pass
                assert time.monotonic() < deadline, 'new boot not yet observed; never reboot again'
                time.sleep(2)
        fence()
        boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
        if a.phase == 'prepare-reboot':
            assert boot == deployment['bootId']
            m.create(boot)
            old_history = history()
            snapshot = inventory()
            first = filesystem(snapshot, part(snapshot, 1))
            target = '/mnt/qs-m5-batch-retained'
            preview = m.api('plans/', {'operations': [{'kind': 'mount-existing-ext4', 'resourceId': first['id'], 'mountPoint': target}]})
            submit('plans/apply/', preview, 'm5-gpt-retained-mount-20261202-r1', 'preserve-file mount')
            m.remote('set -eu\ntest ! -e ' + target + '/sentinel\nprintf %s qs-m5-retained-file > ' + target + '/sentinel\nln ' + target + '/sentinel ' + target + '/hardlink\nchmod 640 ' + target + '/sentinel\nsync')
            file_hash = m.remote('sha256sum ' + target + '/sentinel').split()[0]
            file_stat = m.remote('stat -c %i:%h:%a:%u:%g ' + target + '/sentinel').strip()
            before_config = controls()
            snapshot = inventory()
            last = part(snapshot, 128)
            old_last = filesystem(snapshot, last)['identity']['uuid']
            ready = m.api('editor/inspect/', {'diskId': deployment['batchDisk']['id'], 'rangeId': last['id']})
            check('actual mounted first partition stays outside explicit last-partition scope', ready.get('ready') is not None and first['identity']['uuid'] == batch['partitions'][0]['fsUUID'])
            drafts = [{'id': 'delete-last', 'kind': 'delete', 'resourceId': last['id']}, {'id': 'replace-last', 'kind': 'create', 'startSector': last['extent']['startSector'], 'bytes': last['capacity']['blockBytes'], 'alignmentMiB': 4, 'noMount': True, 'partitionName': 'M5 替换末分区'}]
            preview = m.api('editor/plans/', {'ready': ready['ready'], 'operations': drafts})
            check('real replacement review preserves all 127 other partitions and bound old filesystem', len(preview['preserved']) == 127 and len(preview['operations']) == 2 and preview['operations'][1]['number'] == 128 and old_last in preview['operations'][0]['oldUUIDs'])
            body = {'plan': preview['plan'], 'confirmation': preview['confirmation'], 'acknowledged': True, 'idempotencyKey': 'm5-gpt-neighbor-replace-20261202-r1'}
            r['replacementApplyBytes'] = len(json.dumps(body, ensure_ascii=False, separators=(',', ':')).encode())
            check('native 128-partition signed scope fits existing request limit', r['replacementApplyBytes'] < 512 * 1024)
            replacement = submit('layout/apply/', preview, body['idempotencyKey'], 'replace unmounted last partition only')
            snapshot = inventory()
            expected = []
            for item in batch['partitions']:
                current = part(snapshot, item['number'])
                fs = filesystem(snapshot, current)
                if item['number'] != 128:
                    assert current['identity']['uuid'] == item['partUUID'] and fs['identity']['uuid'] == item['fsUUID']
                else:
                    assert fs['identity']['uuid'] != old_last and fs['identity']['uuid'] == preview['operations'][1]['fsUUID'] and current['details']['partitionName'] == 'M5 替换末分区' and not fs['mounts']
                expected.append({'number': item['number'], 'partUUID': current['identity']['uuid'], 'fsUUID': fs['identity']['uuid']})
            check('mounted neighbor file hardlink inode UUID and configuration preserved', filesystem(snapshot, part(snapshot, 1))['mounts'] == [target] and m.remote('sha256sum ' + target + '/sentinel').split()[0] == file_hash and m.remote('stat -c %i:%h:%a:%u:%g ' + target + '/sentinel').strip() == file_stat and controls().splitlines()[1:] == before_config.splitlines()[1:])
            check('original batch and browser task records not rewritten by later layout', history() == old_history)
            ids += [v['taskId'] for v in r['acceptances']]
            r.update(beforeBootId=boot, partitions=expected, batchMount=target, fileSHA256=file_hash, fileStat=file_stat, originalHistory=old_history, fullHistory=history(), historyTaskIds=ids, configurationProof=controls(), uiFile=browser.get('retainedFile'), uiFilesystems=browser.get('filesystems', []), status='ordinary-reboot-requested-after-real-neighbor-retention', rebootRequests=1)
            save()
            try:
                m.remote('reboot')
            except RuntimeError as exc:
                r['transport'] = str(exc)
                save()
        else:
            previous = json.loads(a.previous.read_text())
            assert previous['status'] == 'ordinary-reboot-requested-after-real-neighbor-retention' and previous['rebootRequests'] == 1
            deadline = time.monotonic() + 180
            while boot == previous['beforeBootId']:
                assert time.monotonic() < deadline, 'new boot unknown; never reboot again'
                time.sleep(2)
                try:
                    boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                except RuntimeError:
                    pass
            m.create(boot)
            deadline = time.monotonic() + 120
            settled = 0
            while True:
                snapshot = inventory()
                expected_mounts = {v['fsUUID']: ([previous['batchMount']] if v['number'] == 1 else []) for v in previous['partitions']}
                ui_file = previous.get('uiFile')
                for item in previous.get('uiFilesystems', []):
                    expected_mounts[item['uuid']] = [ui_file['mount']] if item['uuid'] == ui_file['uuid'] else []
                actual = {v['identity'].get('uuid'): v['mounts'] for v in snapshot['resources'] if v['kind'] == 'filesystem'}
                ready = all(uuid in actual and actual[uuid] == mounts for uuid, mounts in expected_mounts.items())
                settled = settled + 1 if ready else 0
                if settled >= 3:
                    break
                assert time.monotonic() < deadline, 'exact configured mount choices did not settle; preserve this boot and files'
                time.sleep(2)
            for item in previous['partitions']:
                current = part(snapshot, item['number'])
                fs = filesystem(snapshot, current)
                assert current['identity']['uuid'] == item['partUUID'] and fs['identity']['uuid'] == item['fsUUID']
                if item['number'] != 1:
                    assert not fs['mounts'], 'format-only partition unexpectedly mounted'
            check('new ordinary boot retains all 128 partition and filesystem UUIDs', len(previous['partitions']) == 128)
            target = previous['batchMount']
            check('retained file hardlink inode and UUID mount survive ordinary boot', filesystem(snapshot, part(snapshot, 1))['mounts'] == [target] and m.remote('sha256sum ' + target + '/sentinel').split()[0] == previous['fileSHA256'] and m.remote('stat -c %i:%h:%a:%u:%g ' + target + '/sentinel').strip() == previous['fileStat'])
            ui = previous['uiFile']
            if ui:
                check('UI-created existing EXT4 file UUID and manual mount survive ordinary boot', any(v['kind'] == 'filesystem' and v['identity'].get('uuid') == ui['uuid'] and v['mounts'] == [ui['mount']] for v in snapshot['resources']) and m.remote('sha256sum ' + shlex.quote(ui['mount'] + '/a-sentinel')).split()[0] == ui['sha256'])
            for item in previous.get('uiFilesystems', []):
                fs = next(v for v in snapshot['resources'] if v['kind'] == 'filesystem' and v['identity'].get('uuid') == item['uuid'])
                assert fs['currentPath'] == item['path']
                if item['uuid'] != ui['uuid']: assert not fs['mounts'], '4K UI NoMount partition unexpectedly mounted'
            if ui: check('all 13 native 4K UI UUIDs preserved; remaining 12 stay unmounted', len(previous['uiFilesystems']) == 13)
            ids = previous['historyTaskIds']
            check('all completed original task records and full configuration are unchanged; no replay', history() == previous['fullHistory'] and controls() == previous['configurationProof'])
            r.update(status='passed-ordinary-boot-after-128-batch-and-scoped-neighbor-replacement', bootId=boot, configurationProof=controls(), originalApplyReplayCount=0)
            save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-retention-tasks-and-files', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'newApplyCount': len(r['acceptances']), 'rebootRequests': r['rebootRequests']}))


if __name__ == '__main__':
    main()
