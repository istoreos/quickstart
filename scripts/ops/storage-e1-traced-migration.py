#!/usr/bin/env python3
"""One normal or interrupted migration in the explicitly authorized E1 guest."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import time

from storage_e1_observer import NativeObserver


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for name in ['private-helper', 'started', 'qualified', 'enabled', 'private-submission', 'out']:
        p.add_argument('--' + name, required=True, type=Path)
    p.add_argument('--mode', required=True, choices=['normal', 'interrupt'])
    p.add_argument('--normal-evidence', type=Path)
    p.add_argument('--watcher', type=Path)
    p.add_argument('--stop-stack-watcher', type=Path, help='extra2 stage-specific native pidfd-bound SIGUSR1 observer')
    a = p.parse_args()
    v, qualified, enabled = [json.loads(path.read_text()) for path in [a.started, a.qualified, a.enabled]]
    expected = {4: ('user-approved-E1-extra1-20261203', 28372), 5: ('user-approved-E1-extra2-20261204', 28472)}
    assert v['round'] in expected
    authorization, port = expected[v['round']]
    assert v['additionalRoundAuthorization'] == authorization
    assert v['dmi'] == enabled['dmi'] == 'QS-M5-ROOTQUAL-20261203' and v['sshPort'] == port
    assert qualified['status'] == 'passed-native-SDK-maintenance-reenter-and-independent-consumer-only'
    interrupt = a.mode == 'interrupt'
    assert bool(a.stop_stack_watcher) == (v['round'] == 5)
    assert interrupt == bool(a.normal_evidence) == bool(a.watcher)
    normal = json.loads(a.normal_evidence.read_text()) if interrupt else None
    if normal:
        assert normal['status'] in ['passed-extra1-native-normal-copy-only', 'passed-extra2-native-normal-copy-only']
        assert normal['bootId'] == qualified['bootId'] and normal['migrationApplyCount'] == 1
        assert json.loads((a.normal_evidence.parent / 'native-observer.json').read_text())['traceComplete']
    assert a.private_submission.parent == Path('/tmp') and not a.private_submission.exists()
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(port)
    a.out.mkdir(exist_ok=False)
    boot, root = qualified['bootId'], qualified['rootAssociation']
    r = {'status': 'authorized-copy-preflight-only', 'roundAuthorization': authorization, 'mode': a.mode, 'bootId': boot, 'root': root,
         'checks': [], 'tasks': [], 'lvmApplyCount': 0, 'migrationApplyCount': 0,
         'signalCount': 0, 'manualServiceStarts': 0, 'rebootRequests': 0}
    private, observer, watcher, stack_watcher = {}, None, None, None
    watch_dir = '/tmp/qs-e1-copy-r1'
    stack_folder = '/tmp/qs-e1-stop-extra2' + ('-interrupt' if interrupt else '')
    stack_files_before = set()
    fd = os.open(a.private_submission, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    private_file = os.fdopen(fd, 'w')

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
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])

    def controls():
        return m.remote('sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/root-restore.json /overlay/upper/etc/quickstart/storage/root-maintenance.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json')

    def preview(route, draft):
        deadline = time.monotonic() + 60
        while True:
            try:
                return m.api(route, draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= deadline:
                    raise
                time.sleep(2)

    def apply(route, ready, label):
        fence()
        key = secrets.token_hex(16)
        private[label] = {'key': key, 'plan': ready, 'state': 'acceptance-unknown-original-key-only'}
        secret_save()
        r['lvmApplyCount' if label == 'target' else 'migrationApplyCount'] += 1
        r['status'] = 'acceptance-unknown-original-key-only'
        save()
        try:
            task = m.api(route, {'plan': ready['plan'], 'idempotencyKey': key, 'confirmation': ready['confirmation'], 'acknowledged': True})
        except RuntimeError:
            found = m.api('task-by-key/?key=' + key)
            assert found['state'] == 'found', 'unknown acceptance; no replay'
            task = found['task']
        private[label].update(taskID=task['id'], state='accepted')
        secret_save()
        r['tasks'].append({'label': label, 'id': task['id'], 'state': task['state']})
        save()
        return task

    def wait(task):
        deadline = time.monotonic() + 240
        while task['state'] in ['queued', 'running']:
            assert time.monotonic() < deadline, 'original task only; no new attempt'
            if observer:
                observer.snapshot('original-task')
            time.sleep(2)
            task = m.api('task/?id=' + task['id'])
        r['tasks'][-1].update({k: task[k] for k in ['state', 'steps', 'error'] if k in task})
        save()
        return task

    def fixture_proof(path):
        return m.remote('cd ' + path + '/qs-e1-copy\nsha256sum *.bin\nstat -c %a:%u:%g:%h 000.bin 000.hard\nreadlink first')

    def finish_stack_probe():
        nonlocal stack_watcher
        if stack_watcher is None:
            return
        if stack_watcher.poll() is None:
            m.remote('touch ' + stack_folder + '/stop')
        out, err = stack_watcher.communicate(timeout=5)
        code = stack_watcher.returncode
        stack_watcher = None
        (a.out / 'stop-stack.stderr').write_text(err)
        r['stopStackProbe'] = json.loads(out) if out.strip() else {'status': 'no-complete-stack-signal-receipt', 'exitCode': code}
        private_dir = Path('/tmp/qs-e1-extra2-stop-stacks-' + a.mode + '-private')
        private_dir.mkdir(mode=0o700, exist_ok=False)
        files = m.remote('for f in /var/run/docker/goroutine-stacks-* /tmp/goroutine-stacks-*; do test -f "$f" && printf "%s\\n" "$f"; done; true').splitlines()
        r['stopStackFiles'] = []
        for file in files:
            if file in stack_files_before:
                continue
            assert re.fullmatch('/(?:var/run/docker|tmp)/goroutine-stacks-[A-Za-z0-9:._+-]+', file)
            raw = m.remote('cat ' + file)
            fd = os.open(private_dir / Path(file).name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, 'w') as f:
                f.write(raw)
            summary = []
            for line in raw.splitlines():
                if line.startswith('goroutine ') or line.startswith('created by '):
                    summary.append(line)
                elif line and not line[0].isspace():
                    summary.append(line.rsplit('(', 1)[0])
                elif re.match(r'\s+\S+\.go:[0-9]+', line):
                    summary.append(line.strip().split(' +0x')[0])
            name = Path(file).name
            (a.out / (name + '.functions.txt')).write_text('\n'.join(summary) + '\n')
            r['stopStackFiles'].append({'name': name, 'bytes': len(raw.encode()), 'sha256': hashlib.sha256(raw.encode()).hexdigest(), 'rawStoredPrivately': True, 'publicArgumentsRemoved': True})
        save()

    try:
        fence()
        m.create(boot)
        status = m.api('sandbox/')
        check('qualified original managed root and boot still running', status['state'] == 'running' and status['readState'] == 'fresh' and status['current']['uuid'] == root['volume']['fsUUID'])
        docker = m.api('docker/')
        source = normal['targetPath'] if normal else enabled['dockerDataRoot']
        assert re.fullmatch('/mnt/volume-[a-f0-9]{24}/docker', source)
        check('original independent container and active source ready', docker['ready'] and docker['runtime']['path'] == source and docker['runtime']['containerIds'] == [enabled['containerID']])
        if normal:
            old = m.api('task/?id=' + normal['migrationTaskID'])
            check('preceding normal migration is a known terminal success', old['state'] == 'succeeded' and docker['handoff']['phase'] == 'active')
            r['normalTaskProof'] = m.remote('sha256sum /etc/quickstart/storage/tasks/' + old['id'] + '.json')
        r.update(rootProofBefore=controls(), dockerConfigBefore=m.remote('sha256sum /etc/config/dockerd'), sourcePath=source)
        ready = preview('lvm/plans/', {'operations': [{'kind': 'create-system-volume', 'resourceId': 'lv:' + root['pool']['poolUUID'], 'purpose': 'generic', 'bytes': '1073741824', 'name': 'E1 ' + a.mode + ' target', 'initialization': 'mount'}]})
        if interrupt:
            assert a.watcher == Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m5-docker-copy-watch-20261203/watch')
            digest = hashlib.sha256(a.watcher.read_bytes()).hexdigest()
            assert digest == '1a8457d4468efff83dc169080d7deb187f0244a8a007ebfdbeb72b3fbcda664b'
            m.remote('test ! -e ' + watch_dir + ' && mkdir -m 700 ' + watch_dir)
            scp = ['scp', '-O', *m.SSH[1:]]
            scp[scp.index('-p')] = '-P'
            scp.pop()
            native = watch_dir + '/watch'
            subprocess.run([*scp, str(a.watcher), 'root@127.0.0.1:' + native], check=True, capture_output=True)
            assert m.remote('sha256sum ' + native).split()[0] == digest
            m.remote('chmod 755 ' + native)
            watch_command = native + ' --boot ' + boot + ' --source ' + source + ' --target ' + ready['volume']['mountPoint'] + '/docker --stop-file ' + watch_dir + '/stop'
            r['watcherProbe'] = json.loads(m.remote(watch_command + ' --probe'))
            check('native timer and pidfd capability verified before target creation', r['watcherProbe']['status'] == 'passed-readonly-native-timer-and-pidfd' and r['watcherProbe']['signals'] == 0)
        task = wait(apply('layout/apply/', ready, 'target'))
        check('one original generic EXT4 create format mount workflow succeeds', task['state'] == 'succeeded')
        registry = json.loads(m.remote('cat /etc/quickstart/storage/system-volumes.json'))
        target = next(x for x in registry['volumes'] if x['id'] == ready['volume']['id'])
        inventory = m.api('inventory/?refresh=1')
        fs = next(x for x in inventory['resources'] if x['kind'] == 'filesystem' and x['identity'].get('uuid') == target['fsUUID'])
        check('separate UUID and backend generated mount are verified', fs['mounts'] == [target['mountPoint']] and target['purpose'] == 'generic' and target['fsUUID'] not in [root['volume']['fsUUID'], docker['handoff']['parameters']['target']['uuid']])
        dest = target['mountPoint'] + '/docker'
        assert re.fullmatch('/mnt/volume-[a-f0-9]{24}/docker', dest) and dest != source
        r.update(targetVolume=target, targetPath=dest, targetFilesystemID=fs['id'])
        if not interrupt:
            fixture = source + '/qs-e1-copy'
            m.remote('set -eu\ntest ! -e ' + fixture + '\nmkdir -m 700 ' + fixture + '\ndd if=/dev/urandom of=' + fixture + '/000.bin bs=1048576 count=2 2>/dev/null\ni=1\nwhile test "$i" -lt 128; do n=$(printf %03d "$i"); cp ' + fixture + '/000.bin ' + fixture + '/"$n".bin; i=$((i+1)); done\nchmod 640 ' + fixture + '/*.bin\nln ' + fixture + '/000.bin ' + fixture + '/000.hard\nln -s 000.bin ' + fixture + '/first\nsync')
        r['sourceFixtureProof'] = fixture_proof(source)
        check('owned 256 MiB fixture and original container contents retained', len(r['sourceFixtureProof'].splitlines()) == 131 and 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        if normal:
            check('normal copy source matches original fixture bytes and links', r['sourceFixtureProof'] == normal['sourceFixtureProof'])
        ready = preview('docker/plans/', {'kind': 'migrate', 'resourceId': fs['id'], 'mountPoint': target['mountPoint'], 'path': dest})
        check('signed review binds original source and exact separate target without mutation', ready['source']['path'] == source and ready['target']['path'] == dest and ready['target']['uuid'] == target['fsUUID'] and controls() == r['rootProofBefore'] and m.remote('sha256sum /etc/config/dockerd') == r['dockerConfigBefore'])
        observer = NativeObserver(m, v, boot, a.out, a.mode + '-copy', source, dest)
        observer.start()
        if a.stop_stack_watcher:
            assert a.stop_stack_watcher in [Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m5-docker-stop-stack-20261204') / name for name in ['watch', 'watch-v2']]
            assert not a.stop_stack_watcher.is_symlink()
            m.remote('test ! -e ' + stack_folder + ' && mkdir -m 700 ' + stack_folder)
            scp = ['scp', '-O', *m.SSH[1:]]
            scp[scp.index('-p')] = '-P'
            scp.pop()
            native_stack = stack_folder + '/watch'
            subprocess.run([*scp, str(a.stop_stack_watcher), 'root@127.0.0.1:' + native_stack], check=True, capture_output=True)
            r['stopStackWatcherSHA256'] = hashlib.sha256(a.stop_stack_watcher.read_bytes()).hexdigest()
            assert m.remote('sha256sum ' + native_stack).split()[0] == r['stopStackWatcherSHA256']
            m.remote('chmod 755 ' + native_stack)
            pids = m.remote('pidof dockerd').split()
            assert len(pids) == 1 and pids[0].isdecimal()
            tick = m.remote('cat /proc/' + pids[0] + '/stat').rsplit(')', 1)[1].split()[19]
            assert tick.isdecimal()
            stack_files_before = set(m.remote('for f in /var/run/docker/goroutine-stacks-* /tmp/goroutine-stacks-*; do test -f "$f" && echo "$f"; done; true').splitlines())
            stack_watcher = subprocess.Popen(m.SSH + [native_stack + ' --boot ' + boot + ' --pid ' + pids[0] + ' --start ' + tick + ' --phase ' + a.mode], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            deadline = time.monotonic() + 10
            while m.remote('test -f ' + stack_folder + '/ready && echo ready || true').strip() != 'ready':
                assert stack_watcher.poll() is None and time.monotonic() < deadline, 'baseline stack probe must be ready before the one migration'
                time.sleep(.1)
        if interrupt:
            watcher = subprocess.Popen(m.SSH + [watch_command], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        task = apply('docker/apply/', ready, 'migration')
        r['migrationTaskID'] = task['id']
        save()
        task = wait(task)
        observer.snapshot('terminal')
        finish_stack_probe()
        r['handoffAfter'] = json.loads(m.remote('cat /etc/quickstart/storage/docker.json'))
        if interrupt:
            if watcher.poll() is None:
                m.remote('touch ' + watch_dir + '/stop')
            out, err = watcher.communicate(timeout=5)
            (a.out / 'watch.stderr').write_text(err)
            if out.strip():
                r['signal'] = json.loads(out)
                r['signalCount'] = r['signal'].get('killSignals', 0)
                save()
            check('actual descriptor bound rsync was interrupted', watcher.returncode == 0 and r['signal'].get('signal') == 'SIGKILL')
            r['signalCount'] = 1
            check('original task records copy failure and does not switch', task['state'] == 'failed' and any(step['name'] == '复制Docker数据（保留原目录）' and step.get('error') for step in task['steps']) and r['handoffAfter']['phase'] == 'copying')
            counts = m.remote('n=0; for f in ' + dest + '/qs-e1-copy/[0-9][0-9][0-9].bin; do test -f "$f" && n=$((n+1)); done; echo "$n"').strip()
            r['targetCompleteFixtureFiles'] = int(counts)
            check('target remains genuinely partial and source config did not switch', 0 < int(counts) < 128 and m.remote('sha256sum /etc/config/dockerd') == r['dockerConfigBefore'])
        else:
            check('normal migration succeeds before the interrupted case', task['state'] == 'succeeded')
            after = m.api('docker/')
            container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-rootqual-evidence"))
            check('native restart uses exact new root and original container image', after['ready'] and after['runtime']['path'] == dest and after['runtime']['containerIds'] == [enabled['containerID']] and container['Id'] == enabled['containerID'] and container['Image'] == enabled['imageID'] and container['State']['Running'] and container['GraphDriver']['Data']['UpperDir'].startswith(dest + '/overlay2/'))
            check('copied fixture retains all original bytes modes links and symlink', fixture_proof(dest) == r['sourceFixtureProof'] and 'QS_M3_DOCKER_FIXTURE_OK' in m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-rootqual-evidence /qs-fixture'))
        check('source fixture and root point restore maintenance task bytes unchanged', fixture_proof(source) == r['sourceFixtureProof'] and controls() == r['rootProofBefore'])
        found = m.api('task-by-key/?key=' + private['migration']['key'])
        check('original key resolves exact terminal migration with no replay', found['state'] == 'found' and found['task']['id'] == task['id'] and found['task']['state'] == task['state'])
        fence()
        observer.finish()
        r['status'] = 'passed-extra' + str(v['round'] - 3) + '-native-' + ('partial-copy-interruption-only' if interrupt else 'normal-copy-only')
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-extra1-native-migration-and-both-directories', error=str(exc))
        save()
        raise
    finally:
        private_file.close()
        finish_stack_probe()
        if watcher and watcher.poll() is None:
            m.remote('touch ' + watch_dir + '/stop')
            try:
                watcher.communicate(timeout=5)
            except subprocess.TimeoutExpired:
                watcher.terminate()
        if observer:
            observer.finish()
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'migrationTaskID': r.get('migrationTaskID'), 'signalCount': r['signalCount']}))


if __name__ == '__main__':
    main()
