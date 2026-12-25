#!/usr/bin/env python3
"""Explicit after-switch continuation in E1's one newly authorized guest."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import secrets
import time

from storage_e1_observer import NativeObserver


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'prior', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--after-network-fixture', type=Path, help='explicit owned-guest native LAN correction evidence')
    a = p.parse_args()
    v, before = [json.loads(path.read_text()) for path in [a.started, a.prior]]
    assert v['round'] == 4 and v['additionalRoundAuthorization'] == 'user-approved-E1-extra1-20261203'
    if a.after_network_fixture:
        fixture = json.loads(a.after_network_fixture.read_text())
        assert fixture['status'] == 'passed-new-guest-native-LAN-fixture-only' and fixture['bootId'] == before['bootId']
        assert before['status'] == 'stopped-preserve-original-after-switch-continuation'
        assert len(before['tasks']) == 4 and [x['state'] for x in before['tasks']] == ['succeeded', 'succeeded', 'failed', 'failed']
    else:
        assert before['status'] == 'stopped-preserve-native-root-preparation'
        assert len(before['tasks']) == 3 and [x['state'] for x in before['tasks']] == ['succeeded', 'succeeded', 'failed']
    assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
    boot = before['bootId']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    a.out.mkdir(exist_ok=False)
    r = {**before, 'status': 'after-switch-resume-preflight-only', 'checks': [], 'tasks': list(before['tasks']),
         'resumeApplyCount': 0, 'storageApplyCount': len(before['tasks']), 'formatCount': 0,
         'newVolumeCount': 0, 'manualServiceStarts': 0, 'priorEvidence': str(a.prior)}
    r.pop('error', None)
    if a.after_network_fixture:
        r['networkFixtureEvidence'] = str(a.after_network_fixture)
    observer = None

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    try:
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        m.create(boot)
        original = m.api('task/?id=' + before['tasks'][2]['id'])
        check('original migration failed only after successful switch', original['state'] == 'failed' and all(x['state'] == 'succeeded' for x in original['steps'][:6]) and original['steps'][6]['state'] == 'failed' and 'DOCKER_START_NOT_VERIFIED' in original['steps'][6]['error'])
        original_file = '/etc/quickstart/storage/tasks/' + original['id'] + '.json'
        r['originalTaskProof'] = m.remote('sha256sum ' + original_file)
        prior_files = ['/etc/quickstart/storage/tasks/' + task['id'] + '.json' for task in before['tasks']]
        r['allPriorTaskProofs'] = m.remote('sha256sum ' + ' '.join(prior_files))
        state = json.loads(m.remote('cat /etc/quickstart/storage/docker.json'))
        check('exact accepted source and target retain starting phase', state['phase'] == 'starting' and state['parameters']['target']['uuid'] == before['targetVolume']['fsUUID'])
        r['stateBefore'] = state
        preview = m.api('docker/plans/', {'kind': 'resume'})
        params = preview['plan']['request']['parameters']
        check('existing after-switch plan retains bindings and excludes copy', params['kind'] == 'resume' and params['source'] == state['parameters']['source'] and params['target'] == state['parameters']['target'] and len(preview['steps']) == 5 and all('复制Docker' not in step for step in preview['steps']))
        r['configBefore'] = m.remote('sha256sum /etc/config/dockerd /etc/config/fstab')
        observer = NativeObserver(m, v, boot, a.out, 'lan-resume' if a.after_network_fixture else 'prepare-resume', params['source']['path'], params['target']['path'])
        observer.start()
        key = secrets.token_hex(16)
        private = {'key': key, 'plan': preview, 'state': 'acceptance-unknown-original-key-only'}
        fd = os.open(a.private_submission, os.O_CREAT | os.O_EXCL | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(private, f)
            f.flush()
            os.fsync(f.fileno())
        r.update(status='acceptance-unknown-original-key-only', resumeApplyCount=1, storageApplyCount=len(before['tasks']) + 1)
        save()
        try:
            task = m.api('docker/apply/', {'plan': preview['plan'], 'idempotencyKey': key, 'confirmation': preview['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; no replay'
            task = found['task']
        private.update(taskID=task['id'], state='accepted')
        with a.private_submission.open('w') as f:
            json.dump(private, f)
            f.flush()
            os.fsync(f.fileno())
        r['resumeTaskID'] = task['id']
        save()
        deadline = time.monotonic() + 180
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'observe original continuation only'
            observer.snapshot('original-continuation')
            time.sleep(2)
            task = m.api('task/?id=' + task['id'])
        observer.snapshot('terminal')
        r['tasks'].append({k: task[k] for k in ['id', 'state', 'steps', 'error'] if k in task})
        check('single explicit after-switch continuation succeeds without copy', task['state'] == 'succeeded' and not any(step['name'] == '复制Docker数据（保留原目录）' for step in task['steps']))
        after = m.api('docker/')
        check('original owner verifies the same active target', after['ready'] and after['handoff']['phase'] == 'active' and after['runtime']['path'] == params['target']['path'] and after['runtime']['containers'] == 0)
        for path in [params['source']['path'] + '/qs-rootqual-preserved', params['target']['path'] + '/qs-rootqual-preserved']:
            assert m.remote('sha256sum ' + path).split()[0] == before['sentinelBefore']
            assert m.remote('stat -c %a ' + path).strip() == '640'
        check('both original sentinels and original failed task retained', m.remote('sha256sum ' + original_file) == r['originalTaskProof'])
        check('all earlier successful and failed task bytes retained', m.remote('sha256sum ' + ' '.join(prior_files)) == r['allPriorTaskProofs'])
        check('configuration unchanged by after-switch startup continuation', m.remote('sha256sum /etc/config/dockerd /etc/config/fstab') == r['configBefore'])
        r['dockerAfter'] = after
        root = m.api('sandbox/')
        r['sandboxAfter'] = root
        check('base root is verified off after original native source bind released', root['state'] == 'off' and root['readState'] == 'fresh' and root['current']['uuid'] == v['baseUuid'])
        observer.finish()
        r.update(status='passed-native-independent-data-preparation-only')
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-after-switch-continuation', error=str(exc))
        save()
        raise
    finally:
        if observer:
            observer.finish()
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'resumeApplyCount': r['resumeApplyCount'], 'resumeTaskID': r.get('resumeTaskID')}))


if __name__ == '__main__':
    main()
