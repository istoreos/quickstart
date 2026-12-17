#!/usr/bin/env python3
"""One real GPT batch apply, or read-only observation of that original task."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import struct
import subprocess
import time
import uuid
import zlib


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['apply', 'observe'], required=True)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--deployment', type=Path, required=True)
    p.add_argument('--replace-existing', action='store_true')
    p.add_argument('--attempt', type=int, choices=[2, 3, 4, 6], default=2)
    p.add_argument('--request', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    deployment = json.loads(a.deployment.read_text())
    assert deployment['status'] == 'passed-owned-gpt-cold-boot-and-paired-deployment'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(deployment['sshPort'])
    assert 'http://127.0.0.1:' + str(deployment['webPort']) + '/' in a.private_helper.read_text()
    disk, boot = deployment['batchDisk'], deployment['bootId']
    assert disk['identity']['key'] == 'serial:QS-M5-GPT-BATCH' and disk['capacity']['blockBytes'] == '8589934592'
    path = disk['currentPath']
    assert re.fullmatch('/dev/nvme[0-9]+n[0-9]+', path)
    sector, total = int(disk['details']['logicalSectorBytes']), int(disk['capacity']['blockBytes'])
    assert sector in [512, 4096]
    a.out.mkdir(exist_ok=False)
    r = {'status': 'checking-owned-gpt-source', 'phase': a.phase, 'bootId': boot, 'diskId': disk['id'], 'diskKey': disk['identity']['key'], 'applyCount': 0, 'checks': []}

    def save():
        temporary = a.out / '.review.json.tmp'
        with temporary.open('w') as stream:
            stream.write(json.dumps(r, ensure_ascii=False, indent=2) + '\n')
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, a.out / 'review.json')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M5-GPT-20261202', boot]
        assert m.remote('cat /sys/class/block/' + path.removeprefix('/dev/') + '/device/serial').strip() == 'QS-M5-GPT-BATCH'
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo unassociated').strip() == 'unassociated'

    def read(start, count):
        assert 0 <= start and count > 0 and start + count <= total // sector
        value = subprocess.run(m.SSH + ['dd if=' + path + ' bs=' + str(sector) + ' skip=' + str(start) + ' count=' + str(count)], capture_output=True, check=True, timeout=60).stdout
        assert len(value) == count * sector
        return value

    def table_boundary():
        return hashlib.sha256(read(0, 34) + read(total // sector - 34, 34)).hexdigest()

    def control():
        return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')

    try:
        fence()
        if a.phase == 'apply':
            snapshot = m.api('inventory/?refresh=1')
            current = next(v for v in snapshot['resources'] if v['id'] == disk['id'])
            existing = [v for v in snapshot['resources'] if v['kind'] == 'partition' and disk['id'] in v['parents']]
            check('same reliable dedicated source with expected initial partition count', current['identity'] == disk['identity'] and current['readState'] == 'fresh' and not current['protected'] and not current['readOnly'] and not current.get('filesystem') and (len(existing) == 128 and current.get('partitionTable') == 'gpt' if a.replace_existing else not existing and not current.get('partitionTable')))
            assert all(not v['mounts'] for v in existing), 'complete the real unmount prerequisite first'
            before, config = table_boundary(), control()
            original_history = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/205eb254b86dcab5f5f5e5b350630c2352544c568fa7127500dfec8296bf61ee.json') if a.replace_existing else None
            ready = m.api('editor/inspect/', {'diskId': disk['id']})
            check('read-only inspection grants ready without an unmount shortcut', ready.get('ready') is not None and not ready.get('unmount'))
            drafts = [{'id': 'new-' + str(i), 'kind': 'create', 'startSector': str((4 * 1048576 + i * 16 * 1048576) // sector), 'bytes': '16777216', 'alignmentMiB': 4, 'noMount': True, 'partitionName': 'M5 分区 ' + str(i + 1)} for i in range(128)]
            if a.replace_existing:
                drafts = [{'id': 'delete-' + p['details']['partitionNumber'], 'kind': 'delete', 'resourceId': p['id']} for p in existing] + drafts
            preview = m.api('editor/plans/', {'ready': ready['ready'], 'operations': drafts})
            all_ops = preview['operations']
            ops = [v for v in all_ops if v['kind'] == 'create']
            creation_drafts = [v for v in drafts if v['kind'] == 'create']
            check('signed real plan contains exactly all 128 names and four-MiB ranges', preview['initializeGPT'] is (not a.replace_existing) and len(all_ops) == (256 if a.replace_existing else 128) and len(ops) == 128 and all(op['id'] == draft['id'] and op['kind'] == 'create' and op['number'] == i + 1 and op['bounds']['start'] == draft['startSector'] and op['bytes'] == draft['bytes'] and op['alignmentMiB'] == 4 and op['noMount'] and not op.get('mountPoint') and op['partitionName'] == draft['partitionName'] for i, (op, draft) in enumerate(zip(ops, creation_drafts))))
            key = 'm5-gpt-batch-256-20261202-r' + str(a.attempt) if a.replace_existing else 'm5-gpt-batch-128-20261202-r1'
            check('preflight leaves actual primary/backup table bytes and configuration unchanged', table_boundary() == before and control() == config and m.api('task-by-key/?key=' + key)['state'] == 'not-found')
            expected = hashlib.sha256(json.dumps(key).encode()).hexdigest()
            r.update(key=key, taskId=expected, plannedOperationCount=len(all_ops), replacesCopiedEmptyFilesystems=a.replace_existing, operations=[{k: v for k, v in op.items() if k in ['id', 'number', 'kind', 'bounds', 'bytes', 'fsUUID', 'expectedPath', 'partitionName', 'alignmentMiB', 'noMount']} for op in ops], configurationProof=config, boundarySHA256Before=before, originalHistoryProof=original_history)
            body = {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True}
            r['applyPayloadBytes'] = len(json.dumps(body, ensure_ascii=False).encode())
            check('actual complete signed request fits the unchanged HTTP budget', r['applyPayloadBytes'] < 512 * 1024)
            r['persistentNoAuto'] = 'persistent-mount' in preview['plan']['request']['capabilities']
            private = Path('/tmp/qs-m5-gpt-batch-r' + str(a.attempt) + '-plan-private.json' if a.replace_existing else '/tmp/qs-m5-gpt-batch-r1-plan-private.json')
            fd = os.open(private, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            with os.fdopen(fd, 'w') as stream:
                json.dump(preview, stream, ensure_ascii=False)
                stream.flush()
                os.fsync(stream.fileno())
            fence()
            r.update(status='acceptance-unknown-query-original-key-only', applyCount=1)
            save()
            task = m.api('layout/apply/', body)
            assert task['id'] == expected
            r.update(status='accepted-original-128-partition-task', acceptedState=task['state'])
            save()
        else:
            request = json.loads(a.request.read_text())
            assert request['applyCount'] == 1 and request['diskId'] == disk['id'] and request['bootId'] == boot
            r['taskId'] = request['taskId']
            r['observationLimitSeconds'] = 5400 if request.get('plannedOperationCount') == 256 else 1800
            deadline, progress = time.monotonic() + r['observationLimitSeconds'], 0
            while True:
                found = m.api('task-by-key/?key=' + request['key'])
                assert found['state'] == 'found' and found['task']['id'] == request['taskId']
                task = found['task']
                r['task'] = {k: task.get(k) for k in ['id', 'state', 'error', 'steps']}
                save()
                if task['state'] not in ['queued', 'running']:
                    break
                assert time.monotonic() < deadline, 'original task still unknown; do not apply again'
                if time.monotonic() >= progress:
                    print(json.dumps({'originalTask': task['id'], 'state': task['state'], 'steps': task['steps'][-3:]}), flush=True)
                    progress = time.monotonic() + 30
                time.sleep(3)
            check('original task completed once without command/journal boundary failure', task['state'] == 'succeeded')
            fence()
            snapshot = m.api('inventory/?refresh=1')
            parts = [v for v in snapshot['resources'] if v['kind'] == 'partition' and disk['id'] in v['parents']]
            check('real inventory has exactly 128 partitions and original disk identity', len(parts) == 128 and next(v for v in snapshot['resources'] if v['id'] == disk['id'])['identity'] == disk['identity'])
            results = []
            for op in request['operations']:
                part = next(v for v in parts if int(v['details']['partitionNumber']) == op['number'])
                fs = next(v for v in snapshot['resources'] if v['kind'] == 'filesystem' and part['id'] in v['parents'])
                assert part['currentPath'] == op['expectedPath'] and part['extent']['startSector'] == op['bounds']['start'] and part['capacity']['blockBytes'] == op['bytes'] and part['details']['partitionName'] == op['partitionName'] and fs['filesystem'] == 'ext4' and fs['identity']['uuid'] == op['fsUUID'] and fs['identity']['reliable'] and not fs['mounts'] and not part['mounts']
                results.append({'number': op['number'], 'resourceId': part['id'], 'fsResourceId': fs['id'], 'path': part['currentPath'], 'partUUID': part['identity']['uuid'], 'fsUUID': fs['identity']['uuid'], 'startSector': part['extent']['startSector'], 'bytes': part['capacity']['blockBytes'], 'name': op['partitionName']})
            r['partitions'] = results
            check('all 128 exact names sizes starts signed EXT4 UUIDs and unmounted results match', len({v['fsUUID'] for v in results}) == 128)
            headers, entries = [], []
            for lba in [1, total // sector - 1]:
                header = read(lba, 1)
                size, crc = struct.unpack_from('<II', header, 12)
                assert header[:8] == b'EFI PART' and 92 <= size <= sector
                clean = bytearray(header[:size]); clean[16:20] = b'\0' * 4
                assert zlib.crc32(clean) == crc
                entry_lba, count, stride, entry_crc = struct.unpack_from('<QIII', header, 72)
                assert count == 128 and stride == 128
                raw = read(entry_lba, (count * stride + sector - 1) // sector)[:count * stride]
                assert zlib.crc32(raw) == entry_crc
                headers.append(header); entries.append(raw)
            check('independent native GPT primary/backup header and entry CRCs agree', entries[0] == entries[1] and headers[0][56:72] == headers[1][56:72] and struct.unpack_from('<QQ', headers[0], 24) == (1, total // sector - 1) and struct.unpack_from('<QQ', headers[1], 24) == (total // sector - 1, 1))
            for item in results:
                raw = entries[0][(item['number'] - 1) * 128:item['number'] * 128]
                start, end = struct.unpack_from('<QQ', raw, 32)
                assert str(uuid.UUID(bytes_le=raw[16:32])) == item['partUUID'] and str(start) == item['startSector'] and (end - start + 1) * sector == int(item['bytes']) and raw[56:128].decode('utf-16-le').rstrip('\0') == item['name']
            check('all kernel inventory entries independently match actual GPT UUIDs names and geometry', True)
            if request.get('persistentNoAuto'):
                from_policy = m.remote("uci -q export fstab")
                sections = from_policy.split("config mount")[1:]
                for item in results:
                    matches = [s for s in sections if "option uuid '" + item['fsUUID'] + "'" in s]
                    assert len(matches) == 1 and "option enabled '0'" in matches[0]
                check('all 128 UUIDs have a durable disabled policy; other control files unchanged', control().splitlines()[1:] == request['configurationProof'].splitlines()[1:])
            else:
                check('format-only batch leaves full fstab Docker registry generation and root association untouched', control() == request['configurationProof'])
            if request.get('originalHistoryProof'):
                check('old completed original 128-creation task remains byte-identical', m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/205eb254b86dcab5f5f5e5b350630c2352544c568fa7127500dfec8296bf61ee.json') == request['originalHistoryProof'])
            r.update(status='passed-real-128-partition-gpt-ext4-readback', configurationProof=control(), gptEntriesSHA256=hashlib.sha256(entries[0]).hexdigest(), originalApplyCount=1, originalHistoryProof=request.get('originalHistoryProof'))
            save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-gpt-task-and-real-results', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'applyCount': r['applyCount'], 'taskId': r.get('taskId')}))


if __name__ == '__main__':
    main()
