#!/usr/bin/env python3
"""One ordinary reboot/read-only verification for the separate 4K UI VM."""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import shlex
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--phase', choices=['request', 'observe'], required=True)
    p.add_argument('--deployment', type=Path, required=True)
    p.add_argument('--browser', type=Path, required=True)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--previous', type=Path)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    deployment, browser = [json.loads(v.read_text()) for v in [a.deployment, a.browser]]
    assert browser['status'] == 'passed' and browser['nativeDisk'] and browser['appliedPartitionCount'] == 13 and browser['finalLayoutApplyCount'] == 1
    assert browser['vmSSHPort'] == deployment['sshPort'] and browser['logicalSectorBytes'] == '4096'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(deployment['sshPort'])
    a.out.mkdir(exist_ok=False)
    r = {'status': 'checking-4k-ordinary-boot', 'phase': a.phase, 'checks': [], 'storageApplyCount': 0, 'rebootRequests': 0}

    def save():
        (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def check(name, ok):
        assert ok, name
        r['checks'].append(name)
        save()

    ids = [v['id'] for v in browser['tasks']]
    assert ids and all(re.fullmatch('[a-f0-9]{64}', v) for v in ids)

    def proof():
        return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json ' + ' '.join('/overlay/upper/etc/quickstart/storage/tasks/' + v + '.json' for v in ids))

    def verify():
        assert m.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M5-GPT-20261202'
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo unassociated').strip() == 'unassociated'
        # SSH/API readiness precedes OpenWrt's ordinary fstab mounts. Observe
        # their actual completion; never issue a mount or change configuration.
        deadline = time.monotonic() + 120
        while True:
            snapshot = m.api('inventory/?refresh=1')
            ready = True
            for item in browser['filesystems']:
                fs = next((v for v in snapshot['resources'] if v['kind'] == 'filesystem' and v['identity'].get('uuid') == item['uuid']), None)
                expected_mounts = [browser['retainedFile']['mount']] if item['uuid'] == browser['retainedFile']['uuid'] else []
                ready = ready and fs is not None and fs['mounts'] == expected_mounts
            if ready:
                break
            assert time.monotonic() < deadline, 'actual configured mounts did not settle; preserve boot and files'
            time.sleep(2)
        disk = next(v for v in snapshot['resources'] if v['id'] == deployment['uiDisk']['id'])
        check('same dedicated two-GiB 4K logical-sector source', disk['identity'] == deployment['uiDisk']['identity'] and disk['capacity']['blockBytes'] == '2147483648' and disk['details']['logicalSectorBytes'] == '4096')
        parts = [v for v in snapshot['resources'] if v['kind'] == 'partition' and disk['id'] in v['parents']]
        assert len(parts) == 13
        for item in browser['filesystems']:
            part = next(v for v in parts if v['id'] == item['partID'])
            fs = next(v for v in snapshot['resources'] if v['kind'] == 'filesystem' and part['id'] in v['parents'])
            assert fs['identity']['uuid'] == item['uuid'] and fs['filesystem'] == 'ext4' and part['capacity']['blockBytes'] == item['bytes'] and int(part['extent']['startSector']) % 1024 == 0 and int(item['bytes']) % (4 * 1048576) == 0
            assert fs['mounts'] == ([browser['retainedFile']['mount']] if item['uuid'] == browser['retainedFile']['uuid'] else [])
        check('all thirteen UUIDs exact four-MiB ranges and explicit mount choices retained', True)
        file = shlex.quote(browser['retainedFile']['mount'] + '/a-sentinel')
        check('existing EXT4 file SHA and UUID-backed manual target retained', m.remote('sha256sum ' + file).split()[0] == browser['retainedFile']['sha256'])
        return m.remote('stat -c %i:%h:%a:%u:%g ' + file).strip()

    try:
        previous = json.loads(a.previous.read_text()) if a.previous else None
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if len(boot) == 36 and (a.phase == 'request' or previous and boot != previous['beforeBootId']):
                    break
            except RuntimeError:
                pass
            assert time.monotonic() < deadline, 'boot not verified; never repeat reboot'
            time.sleep(2)
        m.create(boot)
        stat = verify()
        if a.phase == 'request':
            assert boot == deployment['bootId']
            r.update(status='one-4k-ordinary-reboot-requested', beforeBootId=boot, controlAndTaskProof=proof(), fileStat=stat, rebootRequests=1)
            save()
            try:
                m.remote('reboot')
            except RuntimeError as exc:
                r['transport'] = str(exc)
                save()
        else:
            assert previous['status'] == 'one-4k-ordinary-reboot-requested' and previous['rebootRequests'] == 1
            check('new boot preserves original tasks and complete configuration without replay', proof() == previous['controlAndTaskProof'] and stat == previous['fileStat'])
            r.update(status='passed-4k-UI-thirteen-partition-ordinary-boot-retention', bootId=boot)
            save()
    except BaseException as exc:
        r.update(status='stopped-preserve-original-4k-UI-tasks-and-files', error=str(exc))
        save()
        raise
    print(json.dumps({'status': r['status'], 'checks': len(r['checks']), 'storageApplyCount': 0, 'rebootRequests': r['rebootRequests']}))


if __name__ == '__main__':
    main()
