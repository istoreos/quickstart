#!/usr/bin/env python3
"""Observe actual partial commit and a later boot, without mounting its root."""
import argparse
import gzip
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--phase', choices=['observe', 'reboot-request', 'later-observe'], required=True)
    p.add_argument('--previous', type=Path)
    p.add_argument('--round', type=int, choices=[1, 2, 3], required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    request = json.loads(a.request.read_text())
    assert request['action'] == 'commit' and request['applyCount'] == 1 and request['fixtureArmedCount'] == 1
    mode = request['mode']
    assert mode in ['base', 'clear']
    data = json.loads(Path(request['dataEvidence']).read_text())
    assert data['status'] == 'passed-commit-running-data' and data['fixtureTag'] == mode + '-fault'
    root = data['root']
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    ssh, http = (26072, 26080) if mode == 'base' else (26172, 26180)
    assert m.SSH[m.SSH.index('-p') + 1] == str(ssh) and 'http://127.0.0.1:' + str(http) + '/' in a.private_helper.read_text()
    prior = json.loads(a.previous.read_text()) if a.previous else None
    a.out.mkdir(exist_ok=False)
    r = {'status': 'observing-original-commit-interruption', 'phase': a.phase, 'mode': mode, 'checks': [], 'taskId': request['expectedTaskId'], 'applyCount': 0, 'rebootRequests': 0, 'rootMountsByVerifier': 0, 'fsckWriteCount': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def load(name):
        return json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/' + name))

    def controls():
        paths = ['root-maintenance.json', 'root-points.json', 'system-volumes.json', 'root-base-generation.json', 'tasks/' + root['taskId'] + '.json', 'tasks/' + request['expectedTaskId'] + '.json', 'qs-commit-fault-intent.json', 'qs-commit-fault-kill.txt', 'qs-commit-fault-exit.txt', 'qs-commit-fault-stop-candidate.txt']
        return m.remote('sha256sum ' + ' '.join('/overlay/upper/etc/quickstart/storage/' + v for v in paths))

    def native_root():
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,vg_uuid,lv_kernel_major,lv_kernel_minor ' + shlex.quote(root['pool']['vgName'])))
        lv = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        assert lv['vg_uuid'] == root['pool']['vgUUID'] and lv['lv_name'] == root['volume']['name'] and int(lv['lv_size']) == int(root['volume']['reservationBytes'])
        number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
        assert re.fullmatch('[0-9]+:[0-9]+', number)
        assert m.remote('cat /sys/dev/block/' + number + '/dm/uuid').strip() == request['rootDmUuid']
        names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
        assert len(names) == 1
        mounts = m.remote('cat /proc/self/mountinfo')
        assert not any(line.split()[2] == number or line.split()[4] in ['/ext_overlay', '/tmp/extroot/overlay'] for line in mounts.splitlines()), 'never mount partial root for observation'
        (a.out / 'mountinfo.txt').write_text(mounts)
        return '/dev/' + names[0], metadata, mounts

    def raw_sha(dev):
        result = subprocess.run(m.SSH + ['sha256sum ' + dev], capture_output=True, text=True, check=True, timeout=180)
        value = result.stdout.split()[0]
        assert re.fullmatch('[a-f0-9]{64}', value)
        return value

    def identities(doc):
        return {v['lv_uuid']: {k: v[k] for k in ['lv_name', 'origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in doc['report'] for v in group['lv']}

    def debug(copy, command):
        return subprocess.run(['debugfs', '-R', command, str(copy)], capture_output=True, check=False)

    def readonly_copy(dev):
        # Reuse the proven compressed read-only capture, decoding only into a
        # NEW blank sparse file. No original/partial EXT4 mount or repair.
        private = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work') / ('m4-cf-' + mode + '-ro-r' + str(a.round) + '-20261202')
        private.mkdir(mode=0o700, exist_ok=False)
        archive, copy = private / 'root.ext4.gz', private / 'root.ext4'
        with archive.open('xb') as stream:
            archive.chmod(0o600)
            subprocess.run(m.SSH + ['gzip -c ' + dev], stdout=stream, stderr=subprocess.PIPE, check=True, timeout=240)
            stream.flush()
            os.fsync(stream.fileno())
        size = int(root['volume']['reservationBytes'])
        digest, count = hashlib.sha256(), 0
        with gzip.open(archive, 'rb') as src, copy.open('xb') as dst:
            copy.chmod(0o600)
            dst.truncate(size)
            while chunk := src.read(1 << 20):
                digest.update(chunk)
                if chunk.count(0) != len(chunk):
                    dst.write(chunk)
                else:
                    dst.seek(len(chunk), 1)
                count += len(chunk)
            dst.flush()
            os.fsync(dst.fileno())
        assert count == size and copy.stat().st_size == size
        with copy.open('rb') as stream:
            assert hashlib.file_digest(stream, 'sha256').hexdigest() == digest.hexdigest()
        archive.chmod(0o400)
        copy.chmod(0o400)
        r['rootReadonlyCopySHA256'], r['rootReadonlyCopyBytes'] = digest.hexdigest(), size
        r['rootReadonlyCopy'] = str(copy)
        check('closed original root raw bytes exactly match retained read-only copy', raw_sha(dev) == digest.hexdigest())
        return copy

    def independent_data(metadata, mounts):
        result = []
        for index, (volume, name, payload) in enumerate([(data['peer'], 'f4c-peer', b'f4c-peer-preserved'), (data['newVolume'], 'f4c-new-peer', b'f4c-new-peer-preserved')]):
            lv = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == volume['uuid'])
            number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
            assert re.fullmatch('[0-9]+:[0-9]+', number)
            names = re.findall(r'^DEVNAME=(dm-[0-9]+)$', m.remote('cat /sys/dev/block/' + number + '/uevent'), re.M)
            assert len(names) == 1
            dev = '/dev/' + names[0]
            check('independent filesystem ' + str(index) + ' original UUID retained', 'UUID="' + volume['fsUUID'] + '"' in m.remote('block info ' + dev))
            actual_mounts = [line.split()[4] for line in mounts.splitlines() if line.split()[2] == number]
            expected = hashlib.sha256(payload).hexdigest()
            item = {'lvUuid': volume['uuid'], 'fsUuid': volume['fsUUID'], 'actualMounts': actual_mounts, 'configuredBefore': volume['mountPoint'], 'fileSHA256': expected}
            if actual_mounts:
                assert len(actual_mounts) == 1
                path = actual_mounts[0] + '/' + name
                check('independent file ' + str(index) + ' bytes inode and attributes retained', m.remote('sha256sum ' + shlex.quote(path)).split()[0] == expected and m.remote('stat -c %i:%h:%a:%u:%g ' + shlex.quote(path)).strip() == data['independentFileStats'][index])
            elif a.phase == 'observe':
                # A partial base can still contain the old mount configuration.
                # Preserve that fact; inspect a COPY, never remount the peer.
                folder = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work') / ('m4-cf-' + mode + '-peer' + str(index) + '-r' + str(a.round) + '-20261202')
                folder.mkdir(mode=0o700, exist_ok=False)
                archive, copy = folder / 'peer.ext4.gz', folder / 'peer.ext4'
                with archive.open('xb') as stream:
                    subprocess.run(m.SSH + ['gzip -c ' + dev], stdout=stream, stderr=subprocess.PIPE, check=True, timeout=120)
                    stream.flush()
                    os.fsync(stream.fileno())
                with gzip.open(archive, 'rb') as src, copy.open('xb') as dst:
                    shutil.copyfileobj(src, dst, 1 << 20)
                    dst.flush()
                    os.fsync(dst.fileno())
                archive.chmod(0o400)
                copy.chmod(0o400)
                assert copy.stat().st_size == int(volume['reservationBytes'])
                with copy.open('rb') as stream:
                    item['rawSHA256'] = hashlib.file_digest(stream, 'sha256').hexdigest()
                check('unmounted peer ' + str(index) + ' copy matches original and file content', raw_sha(dev) == item['rawSHA256'] and debug(copy, 'cat /' + name).stdout == payload)
                item['readonlyCopy'] = str(copy)
            else:
                # The earlier immutable copy is sufficient for file content;
                # later full raw equality proves no data or filesystem replay.
                original = json.loads(Path(prior['initialObservation']).read_text())['independentData'][index]
                check('unmounted peer ' + str(index) + ' raw bytes unchanged at later boot', raw_sha(dev) == original['rawSHA256'])
                item['rawSHA256'] = original['rawSHA256']
            if verified:
                check('verified base auto-mounts independent target ' + str(index), actual_mounts == [volume['mountPoint']])
            result.append(item)
        return result

    # Observation phases are intentionally separate from the one request.
    # The body below never sends an apply or mounts a root filesystem.
    try:
        if a.phase == 'reboot-request':
            assert prior and prior['status'] == 'passed-real-commit-' + mode + '-interruption-isolation'
            boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
            check('same verified interruption boot before one ordinary reboot', boot == prior['bootId'])
            dev, _, _ = native_root()
            check('unmounted original root and terminal proof unchanged before reboot', raw_sha(dev) == prior['rootReadonlyCopySHA256'] and controls() == prior['controlProof'])
            r.update(status='ordinary-reboot-request-recorded-observe-only', beforeBootId=boot, rootReadonlyCopySHA256=prior['rootReadonlyCopySHA256'], controlProof=prior['controlProof'], initialObservation=str(a.previous), rebootRequests=1)
            save()
            try:
                m.remote('reboot')
            except RuntimeError as exc:
                r['transport'] = str(exc)
                save()
            print(json.dumps({'status': r['status'], 'rebootRequests': 1, 'applyCount': 0}))
            return
        if a.phase == 'later-observe':
            assert prior and prior['status'] == 'ordinary-reboot-request-recorded-observe-only' and prior['rebootRequests'] == 1
        before = prior['beforeBootId'] if a.phase == 'later-observe' else request['beforeBootId']
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if re.fullmatch('[a-f0-9-]{36}', boot) and boot != before:
                    break
            except RuntimeError:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('new test boot not observed; never resubmit commit/reboot')
            time.sleep(2)
        r['bootId'] = boot
        check('new boot on exact owned commit fault VM', m.remote('cat /sys/class/dmi/id/product_serial\ncat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   '])
        m.create(boot)
        deadline = time.monotonic() + 120
        while True:
            found = m.api('task-by-key/?key=' + request['key'])
            assert found['state'] == 'found' and found['task']['id'] == request['expectedTaskId']
            task = found['task']
            if task['state'] in ['failed', 'succeeded', 'interrupted']:
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('original commit task not reconciled')
            time.sleep(1)
        intent, stopped = [load(name) for name in ['root-maintenance.json', 'qs-commit-fault-intent.json']]
        killed = m.remote('cat /overlay/upper/etc/quickstart/storage/qs-commit-fault-kill.txt').splitlines()
        exit_code = m.remote('cat /overlay/upper/etc/quickstart/storage/qs-commit-fault-exit.txt').strip()
        candidate = m.remote('cat /overlay/upper/etc/quickstart/storage/qs-commit-fault-stop-candidate.txt').splitlines()
        r.update(intent=intent, stoppedIntent=stopped, killEvidence=killed, stopCandidate=candidate, guardWaitExit=exit_code, steps=task['steps'], response=task.get('response'))
        save()
        phase = 'writing' if mode == 'base' else 'clearing'
        commit = intent['commit']
        check('original failed task retains exact interrupted effect state without replay', task['state'] == 'failed' and intent['phase'] == 'failed' and commit['phase'] == phase and commit == stopped['commit'] and commit['binding'] == request['commitBinding'] and stopped['phase'] == 'armed' and stopped['taskId'] == task['id'])
        check('actual stopped own child and SIGKILL exit bind original task LV and boot', len(killed) == 11 and exit_code == '137' and killed[0] == commit['bootId'] and killed[1] == task['id'] and killed[2] == mode and killed[3] == request['rootDmUuid'] and killed[5] == phase and all(re.fullmatch('[0-9]+', value) for value in killed[8:11]) and killed[6] != killed[7])
        check('kernel actual shell parent and stopped state match killed child', len(candidate) == 6 and candidate[0] == killed[8] and candidate[1] == candidate[2] == killed[10] and candidate[3] == 'T' and candidate[4] == killed[9] and candidate[5] == phase)
        verified = mode == 'clear'
        check('base verification fact never inferred from a partial write', (commit['progress'].get('resultBase') is not None) == verified and (commit['progress']['verifiedObjects'] == commit['progress']['objects']) == verified and (commit.get('cleanup') is not None) == verified)
        check('original RootStore unchanged and no partial root activated', json.loads(m.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json')) == root)
        status = m.api('sandbox/')
        r['sandbox'] = status
        check('base fallback and all sandbox modification reasons remain closed', status['readState'] == 'fresh' and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['maintenance']['taskId'] == task['id'] and status['maintenance']['taskState'] == 'failed' and status['maintenance']['commitPhase'] == phase and status['maintenance'].get('baseVerified', False) == verified and all(status.get(key) for key in ['enableReason', 'resumeReason', 'resetReason', 'commitReason']))
        check('original points registry and successful enable history preserved', load('root-points.json') == data['pointRecords'] and load('system-volumes.json') == data['registry'] and m.remote('sha256sum /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json').split()[0] == data['controlProof'].splitlines()[2].split()[0])
        dev, metadata, mounts = native_root()
        check('all LV UUIDs thin IDs snapshot origins and original filesystem UUID held', identities(metadata) == identities(data['nativeMetadata']) and 'UUID="' + root['volume']['fsUUID'] + '"' in m.remote('block info ' + dev))
        r['independentData'] = independent_data(metadata, mounts)
        counts = m.remote('''set -eu
qs_old=0; qs_new=0; qs_other=0; qs_n=0
while test "$qs_n" -lt 512; do
 qs_leaf=$(printf '000-qs-commit-fault-%06d' "$qs_n")
 case "$(cat /overlay/upper/"$qs_leaf")" in
  qs-commit-base-old) qs_old=$((qs_old+1));;
  qs-commit-base-new) qs_new=$((qs_new+1));;
  *) qs_other=$((qs_other+1));;
 esac
 qs_n=$((qs_n+1))
done
printf '%s %s %s\n' "$qs_old" "$qs_new" "$qs_other"
''').split()
        old, new, other = map(int, counts)
        r['baseSentinels'] = {'old': old, 'new': new, 'other': other}
        check('actual base effect matches stopped writing or verified complete installation', other == 0 and old + new == 512 and (old > 0 and new > 0 if mode == 'base' else old == 0 and new == 512))
        generation = load('root-base-generation.json')
        r['generation'] = generation
        check('independent base generation matches the actual verification boundary', generation['kind'] == ('initial' if mode == 'base' else 'commit') and generation['taskId'] == (root['firmwareId'] if mode == 'base' else request['expectedTaskId']) and (not verified or task['response']['baseDigest'] == commit['progress']['resultBase']['digest']))
        if verified:
            check('verified new base includes complete confirmed fstab', m.remote('sha256sum /etc/config/fstab').split()[0] == data['fstabSHA256'])
        if a.phase == 'observe':
            copy = readonly_copy(dev)
            native_root()  # Source remains unmounted and bound after capture.
            listing = debug(copy, 'ls -p /upper/root/qs-commit-partial-files')
            names = [line.split(b'/')[5] for line in listing.stdout.splitlines() if len(line.split(b'/')) > 6 and re.fullmatch(rb'f[0-9]{6}', line.split(b'/')[5])]
            r['retainedRootLeaves'] = len(names)
            check('original root copy proves no clear or a real partial clear', len(names) == 4096 if mode == 'base' else 0 < len(names) < 4096)
            if mode == 'clear':
                missing = debug(copy, 'stat /upper/root/qs-commit-partial-files/' + killed[6])
                retained = debug(copy, 'cat /upper/root/qs-commit-partial-files/' + killed[7])
                check('sampled missing and surviving root leaf verified without mounting', b'File not found' in missing.stderr and retained.stdout == b'qs-commit-partial-leaf')
            else:
                check('base interruption leaves original root changed-file payload intact', debug(copy, 'cat /upper/000-qs-commit-fault-000000').stdout == b'qs-commit-base-new' and debug(copy, 'cat /upper/000-qs-commit-fault-000511').stdout == b'qs-commit-base-new')
            marker = debug(copy, 'cat /.quickstart-root.json')
            check('original volume marker preserved outside every clear', hashlib.sha256(marker.stdout).hexdigest() == data['controlProof'].splitlines()[-1].split()[0])
            check('native kernel log records qualified process interruption', 'QS-COMMIT-FAULT:' in m.remote('dmesg'))
            rejected = []
            for path, draft in [('sandbox/plans/', {'kind': 'resume', 'resourceId': 'lv:' + root['volume']['uuid']}), *[('sandbox/maintenance/plans/', {'action': action, 'resourceId': 'lv:' + root['volume']['uuid']}) for action in ['reenter', 'reset', 'commit']]]:
                try:
                    m.api(path, draft)
                except RuntimeError as exc:
                    reason = str(exc)
                    assert re.search('MAINTENANCE|COMMIT|SANDBOX_.*PENDING', reason), reason
                    rejected.append({'path': path, 'draft': draft, 'reason': reason})
                else:
                    raise AssertionError('unfinished commit granted a new sandbox plan')
            r['rejectedPlans'] = rejected
            native_root()
            check('resume reenter reset and commit preflights stop before opening partial root', len(rejected) == 4 and raw_sha(dev) == r['rootReadonlyCopySHA256'])
        else:
            r['rootReadonlyCopySHA256'] = raw_sha(dev)
            check('ordinary boot never mounts or changes retained original root bytes', r['rootReadonlyCopySHA256'] == prior['rootReadonlyCopySHA256'])
            check('original task intent points generation and proof history never replayed', controls() == prior['controlProof'])
        r['controlProof'] = controls()
        r['status'] = 'passed-real-commit-' + mode + '-interruption-isolation' if a.phase == 'observe' else 'passed-later-base-boot-without-commit-' + mode + '-replay'
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-commit-volume-and-partial-facts', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'rootMountsByVerifier': 0, 'applyCount': 0, 'rebootRequests': 0}))


if __name__ == '__main__':
    main()
