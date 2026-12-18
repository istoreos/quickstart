#!/usr/bin/env python3
"""Interrupt only a real, descriptor-bound rsync on the qualified owned guest."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import secrets
import shlex
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'qualified', 'enabled', 'private-submission', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--attempt', type=int, choices=[1, 2, 3], required=True)
    p.add_argument('--watcher', type=Path, required=True, help='new lab-only native observer, never installed into production')
    p.add_argument('--previous-failure', type=Path, help='known completed no-signal migration from the preceding observer failure')
    a = p.parse_args()
    v, qualified, enabled = [json.loads(path.read_text()) for path in [a.started, a.qualified, a.enabled]]
    assert v['dmi'] == enabled['dmi'] == 'QS-M5-ROOTQUAL-20261203'
    assert qualified['status'] == 'passed-native-SDK-maintenance-reenter-and-independent-consumer-only'
    assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
    assert a.watcher == Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m5-docker-copy-watch-20261203/watch')
    assert a.watcher.is_file() and not a.watcher.is_symlink()
    previous = json.loads(a.previous_failure.read_text()) if a.previous_failure else None
    assert bool(previous) == (a.attempt > 1)
    if previous:
        assert previous['status'] == 'stopped-preserve-native-Docker-copy-task-and-both-directories'
        assert previous['signalCount'] == 0 and previous['migrationApplyCount'] == 1
        assert previous['bootId'] == qualified['bootId']
    boot, root = qualified['bootId'], qualified['rootAssociation']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'copy-interrupt-preflight-only', 'checks': [], 'tasks': [], 'bootId': boot,
         'root': root, 'lvmApplyCount': 0, 'migrationApplyCount': 0, 'signalCount': 0, 'stopSignalCount': 0,
         'manualServiceStarts': 0, 'rebootRequests': 0, 'qualifiedEvidence': str(a.qualified),
         'enabledEvidence': str(a.enabled)}
    private = {}
    fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    private_file = os.fdopen(fd, 'w')
    watcher = None
    watch_dir = '/tmp/qs-e1-copy-r' + str(a.attempt)

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def secret_save():
        private_file.seek(0)
        json.dump(private, private_file)
        private_file.truncate()
        private_file.flush()
        os.fsync(private_file.fileno())

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        serials = m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()
        assert sorted(x.strip() for x in serials) == sorted([v['batchSerial'], v['uiSerial']])

    def roots():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json')

    def apply(route, ready, label):
        fence()
        key = secrets.token_hex(16)
        private[label] = {'key': key, 'plan': ready, 'state': 'acceptance-unknown-query-only'}
        secret_save()
        r['lvmApplyCount' if label == 'target' else 'migrationApplyCount'] += 1
        r['status'] = 'acceptance-unknown-original-key-only'
        save()
        try:
            task = m.api(route, {'plan': ready['plan'], 'idempotencyKey': key,
                                 'confirmation': ready['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; preserve original key only'
            task = found['task']
        private[label].update(taskID=task['id'], state='accepted')
        secret_save()
        r['tasks'].append({'label': label, 'id': task['id'], 'state': task['state']})
        save()
        return task

    def wait(task, seconds=240):
        deadline = time.monotonic() + seconds
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'only original task observation permitted'
            time.sleep(2)
            task = m.api('task/?id=' + task['id'])
        r['tasks'][-1].update({k: task[k] for k in ['state', 'steps', 'error'] if k in task})
        save()
        return task

    def preview(route, draft):
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api(route, draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(2)

    try:
        fence()
        m.create(boot)
        status = m.api('sandbox/')
        check('qualified original root remains running', status['state'] == 'running' and status['current']['uuid'] == root['volume']['fsUUID'])
        docker = m.api('docker/')
        expected_source = previous['targetPath'] if previous else enabled['dockerDataRoot']
        check('original independent Docker and same container ready before new handoff', docker['ready'] and docker['runtime']['path'] == expected_source and docker['runtime']['containerIds'] == [enabled['containerID']])
        if previous:
            old = m.api('task/?id=' + previous['migrationTaskID'])
            check('preceding no-signal migration is known completed before another fixture attempt', old['state'] == 'succeeded' and docker['handoff']['phase'] == 'active')
            r['precedingTaskID'] = old['id']
            r['previousFailureEvidence'] = str(a.previous_failure)
        r['rootProofBefore'] = roots()
        r['dockerConfigBefore'] = m.remote('sha256sum /etc/config/dockerd')
        ready = preview('lvm/plans/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + root['pool']['poolUUID'],
                                                    'purpose': 'generic', 'bytes': '1073741824', 'name': 'E1 复制中断目标', 'initialization': 'mount'}]})
        m.remote('test ! -e ' + watch_dir + ' && mkdir -m 700 ' + watch_dir)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        native = watch_dir + '/watch'
        subprocess.run([*scp, str(a.watcher), 'root@127.0.0.1:' + native], check=True, capture_output=True)
        digest = hashlib.file_digest(a.watcher.open('rb'), 'sha256').hexdigest()
        assert m.remote('sha256sum ' + native).split()[0] == digest
        m.remote('chmod 755 ' + native)
        probe = native + ' --probe --boot ' + boot + ' --source ' + expected_source + ' --target ' + ready['volume']['mountPoint'] + '/docker --stop-file ' + watch_dir + '/stop'
        r['watcherProbe'] = json.loads(m.remote(probe))
        r['watcherSHA256'] = digest
        check('native observer timer and pidfd capability verified before storage apply', r['watcherProbe']['status'] == 'passed-readonly-native-timer-and-pidfd' and r['watcherProbe']['signals'] == 0)
        task = wait(apply('layout/apply/', ready, 'target'))
        check('one new generic EXT4 target completed through original volume workflow', task['state'] == 'succeeded')
        registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
        target = next(x for x in registry['volumes'] if x['id'] == ready['volume']['id'])
        snap = m.api('inventory/?refresh=1')
        fs = next(x for x in snap['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == target['fsUUID'])
        check('new target has exact separate UUID and one backend-generated mount', fs['mounts'] == [target['mountPoint']] and target['purpose'] == 'generic' and target['fsUUID'] not in [root['volume']['fsUUID'], docker['handoff']['parameters']['target']['uuid']])
        r.update(targetVolume=target, targetFilesystemID=fs['id'], sourcePath=expected_source, targetPath=target['mountPoint'] + '/docker')
        source, dest = r['sourcePath'], r['targetPath']
        assert all(shlex.quote(x) == x and x.startswith('/mnt/') for x in [source, dest])
        fixture = source + '/qs-e1-copy'
        if not previous:
            m.remote('set -eu\ntest ! -e ' + fixture + '\nmkdir -m 700 ' + fixture + '\ndd if=/dev/urandom of=' + fixture + '/000.bin bs=1048576 count=2 2>/dev/null\ni=1\nwhile test "$i" -lt 128; do n=$(printf %03d "$i"); cp ' + fixture + '/000.bin ' + fixture + '/"$n".bin; i=$((i+1)); done\nchmod 640 ' + fixture + '/*.bin\nln ' + fixture + '/000.bin ' + fixture + '/000.hard\nln -s 000.bin ' + fixture + '/first\nsync')
        r['sourceFixtureProof'] = m.remote('cd ' + fixture + '\nsha256sum *.bin\nstat -c %a:%u:%g:%h 000.bin 000.hard\nreadlink first')
        if previous:
            check('known completed preceding copy carries identical retained fixture', r['sourceFixtureProof'] == previous['sourceFixtureProof'])
        check('owned 256 MiB source fixture exists with original container data retained', len(r['sourceFixtureProof'].splitlines()) == 131 and 'QS_M3_DOCKER_FIXTURE_OK' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        ready = preview('docker/plans/', {'kind': 'migrate', 'resourceId': fs['id'], 'mountPoint': target['mountPoint'], 'path': dest})
        check('migration review binds original source and exact new target', ready['source']['path'] == source and ready['target']['path'] == dest and ready['target']['uuid'] == target['fsUUID'] and roots() == r['rootProofBefore'] and m.remote('sha256sum /etc/config/dockerd') == r['dockerConfigBefore'])
        # Native observer uses pidfds; no BusyBox timer dependency or rsync replacement.
        watch_command = native + ' --boot ' + boot + ' --source ' + source + ' --target ' + dest + ' --stop-file ' + watch_dir + '/stop'
        watcher = subprocess.Popen(m.SSH + [watch_command], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        task = apply('docker/apply/', ready, 'migration')
        r['migrationTaskID'] = task['id']
        save()
        out, err = watcher.communicate(timeout=300)
        (a.out / 'watch.stderr').write_text(err)
        check('actual descriptor-bound copy interrupted after first leaf before last', watcher.returncode == 0)
        r['signal'] = json.loads(out)
        r['signalCount'] = 1
        r['stopSignalCount'] = 1
        save()
        task = wait(task)
        check('original task records native copy failure without switching', task['state'] == 'failed' and any(step['name'] == '复制Docker数据（保留原目录）' and step.get('error') for step in task['steps']))
        state = json.loads(m.remote('cat /etc/quickstart/storage/docker.json'))
        r['handoffAfter'] = state
        check('durable copying phase retains original source and new target', state['phase'] == 'copying' and state['parameters']['source']['path'] == source and state['parameters']['target']['path'] == dest)
        check('source fixture all bytes links modes and symlink retained', m.remote('cd ' + fixture + '\nsha256sum *.bin\nstat -c %a:%u:%g:%h 000.bin 000.hard\nreadlink first') == r['sourceFixtureProof'])
        counts = m.remote('set -- ' + dest + '/qs-e1-copy/[0-9][0-9][0-9].bin\nprintf %s "$#"').strip()
        r['targetCompleteFixtureFiles'] = int(counts)
        check('real target remains partial and no automatic retry ran', 0 < int(counts) < 128 and m.remote('sha256sum /etc/config/dockerd') == r['dockerConfigBefore'])
        check('original root association points restore and maintenance bytes unchanged', roots() == r['rootProofBefore'])
        found = m.api('task-by-key/?key=' + private['migration']['key'])
        check('original key resolves original failed task with no reapply', found['state'] == 'found' and found['task']['id'] == task['id'] and found['task']['state'] == 'failed')
        fence()
        r.update(status='passed-real-native-Docker-partial-copy-interruption-only', originalTaskPreserved=True, resumeQualified=False)
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-Docker-copy-task-and-both-directories', error=str(exc))
        save()
        raise
    finally:
        private_file.close()
        if watcher is not None and watcher.poll() is None:
            m.remote('test -d ' + watch_dir + ' && touch ' + watch_dir + '/stop')
            try:
                watcher.communicate(timeout=3)
            except subprocess.TimeoutExpired:
                watcher.terminate()
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'signalCount': r['signalCount'], 'migrationTaskID': r.get('migrationTaskID')}))


if __name__ == '__main__':
    main()
