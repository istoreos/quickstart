#!/usr/bin/env python3
"""One explicit original-flow resume after E1 extra2's proven partial copy."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import time

from storage_e1_observer import NativeObserver


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for name in ['private-helper', 'started', 'interrupted', 'enabled', 'private-submission', 'out']:
        p.add_argument('--' + name, type=Path, required=True)
    a = p.parse_args()
    v, before, enabled = [json.loads(path.read_text()) for path in [a.started, a.interrupted, a.enabled]]
    assert v['round'] == 5 and v['additionalRoundAuthorization'] == 'user-approved-E1-extra2-20261204' and v['sshPort'] == 28472
    assert before['status'] == 'passed-extra2-native-partial-copy-interruption-only' and before['signalCount'] == 1
    assert before['signal']['pidfd'] and before['signal']['killSignals'] == 1
    assert json.loads((a.interrupted.parent / 'native-observer.json').read_text())['traceComplete']
    assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '28472'
    boot, root = before['bootId'], before['root']
    source, dest = before['sourcePath'], before['targetPath']
    assert all(re.fullmatch('/mnt/volume-[a-f0-9]{24}/docker', x) for x in [source, dest]) and source != dest
    a.out.mkdir(exist_ok=False)
    r = {'status': 'copy-resume-preflight-only', 'checks': [], 'bootId': boot,
         'resumeApplyCount': 0, 'formatCount': 0, 'newVolumeCount': 0, 'rebootRequests': 0,
         'manualServiceStarts': 0, 'failedTaskID': before['migrationTaskID']}
    observer = None

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])

    def roots():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json')

    def proof(path):
        return m.remote('cd ' + path + '/qs-e1-copy\nsha256sum *.bin\nstat -c %a:%u:%g:%h 000.bin 000.hard\nreadlink first')

    try:
        fence()
        m.create(boot)
        check('original root histories and all source bytes retained after actual interruption', roots() == before['rootProofBefore'] and proof(source) == before['sourceFixtureProof'])
        old = m.api('task/?id=' + r['failedTaskID'])
        check('actual interrupted original task stays failed at copy step', old['state'] == 'failed' and old['steps'][3]['state'] == 'failed')
        failed_file = '/etc/quickstart/storage/tasks/' + r['failedTaskID'] + '.json'
        r['failedTaskProof'] = m.remote('sha256sum ' + failed_file)
        state = json.loads(m.remote('cat /etc/quickstart/storage/docker.json'))
        check('durable original copy intent retains exact source target and UUID', state == before['handoffAfter'] and state['phase'] == 'copying' and state['parameters']['source']['path'] == source and state['parameters']['target']['path'] == dest)
        registry = m.remote('sha256sum /etc/quickstart/storage/system-volumes.json /etc/config/fstab')
        deadline = time.monotonic() + 60
        while True:
            try:
                ready = m.api('docker/plans/', {'kind': 'resume'})
                break
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(2)
        params = ready['plan']['request']['parameters']
        check('explicit signed continuation retains original bindings copy and verification', params['kind'] == 'resume' and params['source'] == state['parameters']['source'] and params['target'] == state['parameters']['target'] and len(ready['steps']) == 8)
        check('review cancel retain original failed task intent config registry and fstab', m.remote('sha256sum ' + failed_file) == r['failedTaskProof'] and json.loads(m.remote('cat /etc/quickstart/storage/docker.json')) == state and m.remote('sha256sum /etc/config/dockerd') == before['dockerConfigBefore'] and m.remote('sha256sum /etc/quickstart/storage/system-volumes.json /etc/config/fstab') == registry)
        observer = NativeObserver(m, v, boot, a.out, 'copy-resume', source, dest)
        observer.start()
        key = secrets.token_hex(16)
        private = {'key': key, 'plan': ready, 'state': 'acceptance-unknown-original-key-only'}
        fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(private, f)
            f.flush()
            os.fsync(f.fileno())
        fence()
        r.update(status='acceptance-unknown-original-key-only', resumeApplyCount=1)
        save()
        try:
            task = m.api('docker/apply/', {'plan': ready['plan'], 'idempotencyKey': key, 'confirmation': ready['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; no replay'
            task = found['task']
        private.update(taskID=task['id'], state='accepted')
        with a.private_submission.open('w') as f:
            json.dump(private, f)
            f.flush()
            os.fsync(f.fileno())
        r['taskID'] = task['id']
        save()
        deadline = time.monotonic() + 240
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'only original continuation observation'
            observer.snapshot('original-resume')
            time.sleep(2)
            task = m.api('task/?id=' + task['id'])
        r['task'] = {k: task[k] for k in ['id', 'state', 'steps', 'error'] if k in task}
        save()
        observer.snapshot('terminal')
        check('one explicit original-flow continuation completes all eight signed business steps', task['state'] == 'succeeded' and [x['name'] for x in task['steps'][:8]] == ready['steps'] and all(x['state'] == 'succeeded' for x in task['steps']))
        after = m.api('docker/')
        container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
        check('same original container and image run natively on exact resumed target', after['ready'] and after['runtime']['path'] == dest and after['runtime']['containerIds'] == [enabled['containerID']] and container['Id'] == enabled['containerID'] and container['Image'] == enabled['imageID'] and container['State']['Running'] and container['GraphDriver']['Data']['UpperDir'].startswith(dest + '/overlay2/'))
        check('source and completed target preserve bytes modes hardlinks and symlink', proof(source) == before['sourceFixtureProof'] == proof(dest) and 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        check('original failed and successful tasks root histories registry and fstab bytes retained', m.remote('sha256sum ' + failed_file) == r['failedTaskProof'] and m.remote('sha256sum ' + before['normalTaskProof'].split()[1]) == before['normalTaskProof'] and roots() == before['rootProofBefore'] and m.remote('sha256sum /etc/quickstart/storage/system-volumes.json /etc/config/fstab') == registry)
        inventory = m.api('inventory/?refresh=1')
        check('same target FS UUID and backend mount retained without format', any(x['kind'] == 'filesystem' and x['identity'].get('uuid') == before['targetVolume']['fsUUID'] and x['mounts'] == [before['targetVolume']['mountPoint']] for x in inventory['resources']))
        found = m.api('task-by-key/?key=' + key)
        check('original continuation key resolves same terminal task without replay', found['state'] == 'found' and found['task']['id'] == task['id'] and found['task']['state'] == 'succeeded')
        fence()
        observer.finish()
        r.update(status='passed-extra2-native-partial-copy-resume-only', root=root, sourcePath=source, targetPath=dest,
                 targetVolume=before['targetVolume'], sourceFixtureProof=before['sourceFixtureProof'], containerID=container['Id'], imageID=container['Image'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-extra2-native-copy-resume', error=str(exc))
        save()
        raise
    finally:
        if observer:
            observer.finish()
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'resumeApplyCount': r['resumeApplyCount'], 'taskID': r.get('taskID')}))


if __name__ == '__main__':
    main()
