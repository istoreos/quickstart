#!/usr/bin/env python3
"""One original native Docker stop, traced on the NEW unused rootqual r3 only."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess
import time

WORK = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'components', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    a = p.parse_args()
    v, base = [json.loads(path.read_text()) for path in [a.started, a.components]]
    assert v['round'] == 3 and v['dmi'] == base['dmi'] == 'QS-M5-ROOTQUAL-20261203'
    assert v['labPath'] == str(WORK / 'm5-rootqual-r3-20261203')
    assert base['status'] == 'observed-native-components-only-root-admission-not-accepted'
    assert v['sshPort'] == 28272 and v['webPort'] == 28280
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '28272'
    boot = base['bootId']
    archive = WORK / 'm5-consumer-fixture-20261203/rootfs.tar'
    digest = hashlib.file_digest(archive.open('rb'), 'sha256').hexdigest()
    assert digest == '7799891d9013b6d54fd687142925b7b7642eef1f94b12ec296ee61cfbad4a8b4'
    a.out.mkdir(exist_ok=False)
    r = {'status': 'native-stop-probe-preflight-only', 'checks': [], 'bootId': boot, 'nativeStopCount': 0,
         'manualDaemonStarts': 0, 'storageApplyCount': 0, 'formatCount': 0, 'rebootRequests': 0,
         'originalMigrationGuestUnchanged': True}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], boot]
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial\ncat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/docker.json && echo absent').strip() == 'absent'

    try:
        fence()
        m.create(boot)
        check('new unused r3 guest has no storage tasks or root association', m.api('tasks/') == [])
        r['controlBefore'] = m.remote('sha256sum /etc/config/dockerd /etc/config/fstab /etc/init.d/dockerd /etc/rc.common /lib/functions/service.sh')
        check('native runtime bytes remain the exact immutable SDK input', sorted(m.remote('sha256sum /usr/bin/dockerd /etc/init.d/dockerd').splitlines()) == sorted(x for x in base['installedHashes'] if x.split()[1] in ['/usr/bin/dockerd', '/etc/init.d/dockerd']))
        info = json.loads(m.remote("docker info --format '{{json .}}'"))
        check('native empty Docker ready without manual service start', info['Containers'] == 0 and info['Driver'] == 'overlay2' and info['DockerRootDir'] == '/overlay/upper/opt/docker')
        folder = '/tmp/qs-e1-native-stop-r3'
        m.remote('test ! -e ' + folder + ' && mkdir -m 700 ' + folder)
        scp = ['scp', '-O', *m.SSH[1:]]
        scp[scp.index('-p')] = '-P'
        scp.pop()
        tar = folder + '/rootfs.tar'
        subprocess.run([*scp, str(archive), 'root@127.0.0.1:' + tar], check=True, capture_output=True)
        assert m.remote('sha256sum ' + tar).split()[0] == digest
        r['imageID'] = m.remote('docker import ' + tar + ' quickstart-e1-stop:20261203').strip()
        r['containerID'] = m.remote('docker run -d --name qs-e1-native-stop --restart always --network none --env QS_M3_FIXTURE=owned-test-container --env QS_M4_KEEP_RUNNING=owned-test-container quickstart-e1-stop:20261203 /qs-fixture').strip()
        proof = m.remote('docker exec --env QS_M4_KEEP_RUNNING= qs-e1-native-stop /qs-fixture')
        check('same real fixture container verifies before original stop', 'QS_M3_DOCKER_FIXTURE_OK 9c910023631f10076af99348ea1811a83529cec7600e2578f6c003faea70d76b' in proof)
        container = json.loads(m.remote("docker inspect --format '{{json .}}' qs-e1-native-stop"))
        r['beforeContainer'] = {k: container[k] for k in ['Id', 'Image', 'State', 'GraphDriver']}
        mounts_before = m.remote('cat /proc/self/mountinfo')
        source = info['DockerRootDir']
        r['beforeMounts'] = [x for x in mounts_before.splitlines() if x.split()[4] == source or x.split()[4].startswith(source + '/')]
        merged = container['GraphDriver']['Data']['MergedDir']
        check('original running container merged mount is observable before stop', any(x.split()[4] == merged for x in r['beforeMounts']))
        fence()
        r.update(status='one-native-stop-outcome-pending-no-replay', nativeStopCount=1)
        save()
        start = time.monotonic()
        code = m.remote('/bin/sh -x /etc/rc.common /etc/init.d/dockerd stop > ' + folder + '/stop-private.log 2>&1; code=$?; echo "$code"').strip()
        r['stopSeconds'] = round(time.monotonic() - start, 3)
        r['stopExitCode'] = int(code)
        trace = m.remote('cat ' + folder + '/stop-private.log')
        r['trace'] = [line for line in trace.splitlines() if any(x in line for x in ['service_stop', 'start-stop-daemon', 'SERVICE_SIG', 'SERVICE_STOP_TIME', 'sleep 1', 'procd_kill'])]
        mounts_after = m.remote('cat /proc/self/mountinfo')
        r['afterMounts'] = [x for x in mounts_after.splitlines() if x.split()[4] == source or x.split()[4].startswith(source + '/')]
        r['writersAfter'] = m.remote('for name in dockerd containerd containerd-shim-runc-v2; do echo "$name:$(pidof "$name" || true)"; done')
        r['mergedRetained'] = any(x.split()[4] == merged for x in r['afterMounts'])
        r['legacyKillObserved'] = any('SERVICE_SIG=KILL' in x or '-s KILL' in x for x in r['trace'])
        check('native stop returned without daemon or shim writers', code == '0' and r['writersAfter'].splitlines() == ['dockerd:', 'containerd:', 'containerd-shim-runc-v2:'])
        check('configuration init and native stop library bytes preserved', m.remote('sha256sum /etc/config/dockerd /etc/config/fstab /etc/init.d/dockerd /etc/rc.common /lib/functions/service.sh') == r['controlBefore'])
        fence()
        r.update(status='observed-one-original-native-stop-only', rootRuntimeQualified=False, copyInterruptionQualified=False,
                 legacyKillAndRetainedMountObserved=r['legacyKillObserved'] and r['mergedRetained'])
        save()
    except BaseException as exc:
        r.update(status='stopped-preserve-native-stop-probe', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'legacyKillObserved': r.get('legacyKillObserved'), 'mergedRetained': r.get('mergedRetained'), 'stopSeconds': r.get('stopSeconds')}))


if __name__ == '__main__':
    main()
