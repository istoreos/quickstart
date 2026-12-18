#!/usr/bin/env python3
"""One ordinary reboot: native anonymous LVM ownership and stale-plan rejection."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import secrets
import shlex
import subprocess
import time
import urllib.error

spec = importlib.util.spec_from_file_location('live', Path(__file__).with_name('storage-api-identity-live.py'))
live = importlib.util.module_from_spec(spec)
spec.loader.exec_module(live)


def host():
    p = subprocess.run(['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.26',
                        'pvesh get /nodes/linkease-n100/qemu/201/status/current --output-format json'],
                       text=True, capture_output=True, timeout=30)
    assert p.returncode == 0
    r = json.loads(p.stdout)
    assert r['qmpstatus'] == 'running'
    budget = subprocess.run(['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.26',
                             'pvesh get /nodes/linkease-n100/storage/local-lvm/status --output-format json'],
                            text=True, capture_output=True, timeout=30)
    assert budget.returncode == 0
    pool = json.loads(budget.stdout)
    assert pool['active'] and pool['avail'] >= 16 * 1024**3, 'reserve host thin-pool space; do not start reboot gate'
    return {'status': r['qmpstatus'], 'pid': r['pid'], 'thinPool': pool, 'errors': {k: {n: v for n, v in d.items() if n.startswith('failed_')} for k, d in r['blockstat'].items()}}


def finish_boot(g, report, saved):
    def operation(label, draft):
        preview = g.api('lvm/plans/', {'operations': [draft]})
        return g.submit(label, 'layout/apply/', preview)

    registry_path = '/etc/quickstart/storage/system-volumes.json'
    registry_bytes = saved['registryBeforeReboot']
    registry = json.loads(registry_bytes)
    volume = next(v for v in registry['volumes'] if v['id'] == report['retainedVolume']['id'])
    resource_id, mount = 'lv:' + volume['uuid'], volume['mountPoint']
    sentinel = mount + '/qs-identity-reboot-file'
    digest, inode = report['retainedVolume']['fileSHA256'], report['retainedVolume']['inode']
    tasks_before, config_before = saved['tasksBeforeReboot'], saved['fstabBeforeReboot']
    old_disk, boot = saved['diskBeforeReboot'], report['newBootId']
    key = saved['stalePlan']['idempotencyKey']
    g.private['stalePlan'] = saved['stalePlan']
    g.r.update(hostBefore=report['hostBefore'], newBootId=boot, retainedVolume=report['retainedVolume'])
    q = shlex.quote
    deadline = time.monotonic() + 120
    while True:
        try:
            snapshot = g.snapshot()
        except urllib.error.HTTPError as error:
            assert error.code in [500, 502, 503] and time.monotonic() < deadline, 'API not ready within bounded startup window'
            time.sleep(2)
            continue
        except (urllib.error.URLError, TimeoutError, ConnectionError):
            assert time.monotonic() < deadline, 'network not ready within bounded startup window'
            time.sleep(2)
            continue
        lv = next((r for r in snapshot['resources'] if r['id'] == resource_id), None)
        if lv and lv['owner'] == 'system' and lv['mounts'] == [mount]:
            break
        assert time.monotonic() < deadline, 'ordinary startup did not restore owned volume/mount; no manual activation or mount'
        time.sleep(2)
    fs = next(r for r in snapshot['resources'] if r['kind'] == 'filesystem' and r['parents'] == [resource_id])
    disk = next(r for r in snapshot['resources'] if r.get('currentPath') == '/dev/sdc' and r['kind'] == 'disk')
    g.check('new anonymous boot identity; original PV/VG/pool ownership reproved without registry rewrite', disk['identity']['key'] != old_disk['identity']['key'] and disk['identity']['scope'] == 'boot' and disk['identity']['bootId'] == boot and g.remote('cat ' + registry_path) == registry_bytes and lv['details']['systemOwnershipState'] == 'verified')
    g.check('native startup automatically activates and mounts same EXT4 UUID/file/hardlink', fs['identity']['uuid'] == volume['fsUUID'] and lv['capacity']['blockBytes'] == '134217728' and g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and g.remote('stat -c %i:%h ' + q(sentinel)).strip() == inode)
    before = g.remote('sha256sum /etc/quickstart/storage/tasks/*.json')
    assert before == tasks_before
    try:
        g.api('layout/apply/', g.private['stalePlan'])
    except Exception as error:
        g.r['stalePlanRejection'] = str(error)
    else:
        raise RuntimeError('old signed plan accepted after reboot; preserve target, stop')
    g.check('old signed grow plan rejected before task/write; no replay of completed tasks', g.remote('sha256sum /etc/quickstart/storage/tasks/*.json') == before and g.api('task-by-key/?key=' + key)['state'] == 'not-found')
    g.check('fstab bytes unchanged across ordinary startup', g.remote('sha256sum /etc/config/fstab') == config_before)
    operation('fresh-grow-after-reboot', {'kind': 'grow-system-volume', 'resourceId': resource_id, 'bytes': '268435456'})
    resources = g.snapshot()['resources']
    lv = next(r for r in resources if r['id'] == resource_id)
    fs = next(r for r in resources if r['kind'] == 'filesystem' and r['parents'] == [resource_id])
    g.check('fresh current-boot operation grows LV and online EXT4, preserving file/UUID', lv['capacity']['blockBytes'] == fs['capacity']['filesystemBytes'] == '268435456' and fs['identity']['uuid'] == volume['fsUUID'] and g.remote('sha256sum ' + q(sentinel)).split()[0] == digest and g.remote('stat -c %i:%h ' + q(sentinel)).strip() == inode)
    operation('unmount-reboot-volume', {'kind': 'unmount-system-volume', 'resourceId': resource_id})
    operation('delete-reboot-volume', {'kind': 'delete-system-volume', 'resourceId': resource_id})
    enabled = g.remote("uci -q get fstab.quickstart_storage_" + volume['fsUUID'].replace('-', '') + '.enabled').strip()
    g.check('deleted volume UUID automount reference retired through original delete workflow', enabled == '0')
    g.r['hostAfter'] = host()
    g.check('hypervisor running; no added disk failure counters', g.r['hostAfter']['errors'] == g.r['hostBefore']['errors'])
    g.check('no new boot IO/EXT4/OOM error', not re.search(r'I/O error|EXT4-fs error|Aborting journal|Out of memory|Killed process', g.remote('dmesg'), re.I))
    g.finish()


def continue_boot(number=3):
    report = json.loads((live.OUT / "lvm-reboot-r2/review.json").read_text())
    assert report["newBootId"] == "b343c440-695c-4e00-8bde-789d1a87aaa3"
    saved = json.loads(Path("/tmp/qs-device-identity-lvm-reboot-r2-private.json").read_text())
    live.BOOT = report["newBootId"]
    if number == 4:
        stopped = json.loads((live.OUT / 'lvm-reboot-r3/review.json').read_text())
        assert stopped['error'] == "NameError: name 'operation' is not defined" and not stopped['tasks']
    g = live.Gate("lvm-reboot", number)
    g.r["continuationOf"] = "lvm-reboot-r2/review.json"
    try:
        finish_boot(g, report, saved)
    except BaseException as error:
        g.r.update(status="stopped-preserve-original-volume-and-tasks", error=type(error).__name__ + ": " + str(error))
        g.save()
        raise
    print(json.dumps({"status":g.r["status"],"checks":len(g.r["checks"]),"tasks":len(g.r["tasks"]),"reboots":0}))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--round', type=int, choices=[1, 2, 3, 4], default=1, help='round 4 is the separately approved one-round continuation; no reboot')
    args = parser.parse_args()
    if args.round in [3, 4]:
        return continue_boot(args.round)
    prior = json.loads((live.OUT / 'lvm-r2/review.json').read_text())
    assert prior['status'] == 'passed-native-anonymous-lvm'
    stopped = None
    if args.round == 2:
        stopped = json.loads((live.OUT / 'lvm-reboot-r1/review.json').read_text())
        assert stopped['status'] == 'stopped-preserve-original-volume-and-tasks'
        assert stopped['newBootId'] == 'b595f56e-6daa-4c7e-812b-a869f6ad2677'
        live.BOOT = stopped['newBootId']
    g = live.Gate('lvm-reboot', args.round)
    try:
        registry_path = '/etc/quickstart/storage/system-volumes.json'
        registry = json.loads(g.remote('cat ' + registry_path))
        assert len(registry['pools']) == 1 and len(registry['volumes']) == (1 if stopped else 0)
        pool = registry['pools'][0]
        assert pool['id'] == prior['pool']['id']
        old_disk = g.disk('/dev/sdc')

        def operation(label, draft):
            preview = g.api('lvm/plans/', {'operations': [draft]})
            task = g.submit(label, 'layout/apply/', preview)
            return preview, task

        mount = '/mnt/qs-native-identity-reboot'
        if stopped:
            original = stopped['retainedVolume']
            assert registry['volumes'][0]['uuid'] == original['uuid']
            assert hashlib.sha256(g.remote('cat ' + registry_path).encode()).hexdigest() == stopped['registrySHA256']
            operation('mount-original-reboot-volume-and-enroll-boot', {'kind': 'mount-system-volume', 'resourceId': 'lv:' + original['uuid'], 'mountPoint': mount})
            volume_id = original['id']
        else:
            preview, _ = operation('create-reboot-volume', {'kind': 'create-system-volume', 'resourceId': 'lv:' + pool['poolUUID'],
                                    'purpose': 'generic', 'bytes': '134217728', 'initialization': 'mount', 'mountPoint': mount,
                                    'name': '匿名盘重启核对卷'})
            volume_id = preview['volume']['id']
        registry_bytes = g.remote('cat ' + registry_path)
        registry = json.loads(registry_bytes)
        volume = next(v for v in registry['volumes'] if v['id'] == volume_id)
        assert volume['autoMount'] and volume['state'] == 'ready'
        resource_id = 'lv:' + volume['uuid']
        sentinel = mount + '/qs-identity-reboot-file'
        q = shlex.quote
        if not stopped:
            g.remote('set -eu\ntest ! -e ' + q(sentinel) + '\nprintf %s qs-native-anonymous-reboot > ' + q(sentinel) +
                     '\nln ' + q(sentinel) + ' ' + q(sentinel + '.link') + '\nsync')
        digest = hashlib.sha256(b'qs-native-anonymous-reboot').hexdigest()
        inode = g.remote('stat -c %i:%h ' + q(sentinel)).strip()
        assert g.remote('sha256sum ' + q(sentinel)).split()[0] == digest
        if stopped:
            g.check('original retained volume remounted through API without reformat or recreation', inode == stopped['retainedVolume']['inode'] and volume['fsUUID'] == stopped['retainedVolume']['filesystemUUID'])
        stale = g.api('lvm/plans/', {'operations': [{'kind': 'grow-system-volume', 'resourceId': resource_id, 'bytes': '268435456'}]})
        key = secrets.token_hex(16)
        g.private['stalePlan'] = {'plan': stale['plan'], 'idempotencyKey': key, 'confirmation': stale['confirmation'], 'acknowledged': True}
        tasks_before = g.remote('sha256sum /etc/quickstart/storage/tasks/*.json')
        config_before = g.remote('sha256sum /etc/config/fstab')
        g.private.update(tasksBeforeReboot=tasks_before, fstabBeforeReboot=config_before, registryBeforeReboot=registry_bytes, diskBeforeReboot=old_disk)
        g.r.update(hostBefore=host(), registrySHA256=hashlib.sha256(registry_bytes.encode()).hexdigest(),
                   retainedVolume={'id': volume_id, 'uuid': volume['uuid'], 'filesystemUUID': volume['fsUUID'], 'fileSHA256': digest, 'inode': inode},
                   systemReboots=1, status='one-reboot-recorded-observe-only')
        g.save()
        old_boot = live.BOOT
        try:
            g.remote('sync\nreboot')
        except Exception:
            pass  # Never repeat a reboot whose response was lost.
        deadline = time.monotonic() + 240
        while time.monotonic() < deadline:
            try:
                boot = g.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if boot != old_boot and re.fullmatch(r'[0-9a-f-]{36}', boot):
                    break
            except Exception:
                pass
            time.sleep(3)
        else:
            raise RuntimeError('no new boot within 240s; do not repeat reboot')
        g.r['newBootId'] = boot
        g.save()
        live.BOOT = boot  # Only fresh observations/admission use the new boot.
        g.m.create(boot)
        finish_boot(g, g.r, g.private)
    except BaseException as error:
        g.r.update(status='stopped-preserve-original-volume-and-tasks', error=type(error).__name__ + ': ' + str(error))
        g.save()
        raise
    print(json.dumps({'status': g.r['status'], 'checks': len(g.r['checks']), 'tasks': len(g.r['tasks']), 'reboots': g.r['systemReboots']}))


if __name__ == '__main__':
    main()
