#!/usr/bin/env python3
"""Read-only files, identity, config and original-task proof after ordinary mount."""
import argparse
import hashlib
import importlib.util
import json
import shlex
import time
from pathlib import Path


def sections(raw):
    values = []
    for line in raw.splitlines():
        p = shlex.split(line, comments=True)
        if not p:
            continue
        if p[0] == 'config':
            values.append({'header': p[1:], 'options': []})
        elif p[0] in ['option', 'list'] and values:
            values[-1]['options'].append(p)
        else:
            raise ValueError('fixture fstab syntax unknown; do not rewrite')
    return [json.dumps(v, sort_keys=True) for v in values]


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--request', type=Path, required=True)
    p.add_argument('--prior', type=Path, help='require a real new boot after this passed proof')
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    r = json.loads(a.request.read_text())
    assert r['status'] == 'passed-production-released-ext4-ordinary-mount-ui' and r['applyCount'] == 1
    root, mount = r['root'], r['mountPoint']
    assert mount == '/mnt/f4b-released-root' and root['volume']['uuid'] == 'CmDjB1-9h6D-439C-hJSJ-X3CZ-t374-XR7oMi'
    data = json.loads(Path(r['dataEvidence']).read_text())
    previous = json.loads(a.prior.read_text()) if a.prior else None
    if previous:
        assert previous['status'] == 'passed-released-ext4-ordinary-mount-native-proof'
    a.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    report = {'status': 'observing-original-mount', 'checks': [], 'applyCount': 0, 'rebootRequests': 0,
              'mountTaskId': r['expectedTaskId'], 'releaseTaskId': r['releaseTaskId']}

    def save():
        (a.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, condition):
        assert condition, name
        report['checks'].append(name)
        save()

    try:
        deadline = time.monotonic() + 180
        while True:
            try:
                boot = m.remote('cat /proc/sys/kernel/random/boot_id').strip()
                if not previous or boot != previous['bootId']:
                    break
            except Exception:
                pass
            if time.monotonic() >= deadline:
                raise TimeoutError('new boot not observed; never resend reboot')
            time.sleep(2)
        report['bootId'] = boot
        check('exact dedicated VM/source and expected actual kernel boot', m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    '] and (boot != previous['bootId'] if previous else boot == r['beforeBootId']))
        if previous:
            m.create(boot)
        deadline = time.monotonic() + 90
        while True:
            status = m.api('sandbox/')
            if status['readState'] == 'fresh':
                break
            if time.monotonic() >= deadline:
                raise TimeoutError('actual root not fresh; preserve original tasks')
            time.sleep(1)
        check('actual base remains off with absent root control; historical release never reclaims the original LV', status['state'] == 'off' and status['current']['kind'] == 'base' and status['current']['uuid'] == root['baseUuid'] and status['association'] is None and status['maintenance']['taskId'] == r['releaseTaskId'] and m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && echo absent').strip() == 'absent')
        task = m.api('task/?id=' + r['expectedTaskId'])
        check('only original ordinary mount task and response are observed', task['state'] == 'succeeded' and task['plan']['request']['parameters']['operations'][0]['kind'] == 'mount-system-volume' and task['steps'] == r['task']['steps'])
        proof = m.remote('sha256sum ' + mount + '/upper/root/qs-f4a-root-data ' + mount + '/upper/root/qs-f4a-root-link /mnt/f4a-independent/f4a-peer; stat -c %i:%h:%a:%u:%g ' + mount + '/upper/root/qs-f4a-root-data ' + mount + '/upper/root/qs-f4a-root-link')
        report['fileProof'] = proof
        actual, expected = proof.splitlines(), data['fileProof'].splitlines()
        check('original files and independent peer retain exact content; original hard links inodes nlink permissions and owner remain', [line.split()[0] for line in actual[:3]] == [line.split()[0] for line in expected[:3]] and actual[3:] == expected[3:])
        peer = next(v for v in r['registryBefore']['volumes'] if v['poolId'] == root['pool']['id'] and v.get('mountPoint') == '/mnt/f4a-independent')
        report['independentFSUUID'] = m.remote('blkid -s UUID -o value ' + shlex.quote('/dev/' + root['pool']['vgName'] + '/' + peer['name'])).strip()
        report['independentFileMetadata'] = m.remote('stat -c %a:%u:%g /mnt/f4a-independent/f4a-peer').strip()
        check('independent peer retains its own actual filesystem UUID permissions and owner', report['independentFSUUID'] == peer['fsUUID'] and report['independentFileMetadata'] == '640:0:0')
        check('existing EXT4 UUID retained without formatting or flattening upper content', m.remote('blkid -s UUID -o value /dev/' + root['pool']['vgName'] + '/' + root['volume']['name']).strip() == root['volume']['fsUUID'])
        metadata = json.loads(m.remote('lvs --reportformat json --units b --nosuffix -o lv_name,lv_uuid,origin_uuid,thin_id,lv_size,lv_attr,vg_uuid,lv_kernel_major,lv_kernel_minor ' + root['pool']['vgName']))
        report['nativeMetadata'] = metadata
        lv = next(v for group in metadata['report'] for v in group['lv'] if v['lv_uuid'] == root['volume']['uuid'])
        mounts = m.remote('cat /proc/self/mountinfo')
        (a.out / 'mountinfo.txt').write_text(mounts)
        number = lv['lv_kernel_major'] + ':' + lv['lv_kernel_minor']
        check('original LV is ordinary data at the chosen mnt directory only; never active root', [line.split()[4] for line in mounts.splitlines() if line.split()[2] == number] == [mount] and lv['lv_size'] == root['volume']['reservationBytes'] and lv['vg_uuid'] == root['pool']['vgUUID'])
        registry = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/system-volumes.json'))
        report['registry'] = registry
        prior_registry = r['registryBefore']
        expected_registry = json.loads(json.dumps(prior_registry))
        volume = next(v for v in expected_registry['volumes'] if v['id'] == root['volume']['id'])
        volume.update(initialization='mount', mountPoint=mount, autoMount=True)
        check('only ordinary mount intent changed; pool original LV FS identity and every peer registration retained', registry == expected_registry)
        fstab = m.remote('cat /etc/config/fstab')
        report['fstabSHA256'] = hashlib.sha256(fstab.encode()).hexdigest()
        # Reconstruct the single documented fixture correction privately. Never
        # put unknown fstab options or private backup content in the report.
        original = Path('/tmp/qs-f4b-fixture-fstab-original.private').read_text()
        parts = original.split('config ')
        for i, part in enumerate(parts):
            if '8fa0b1ff-56ab-4296-8796-87e776f3f19d' in part:
                parts[i] = part.replace("option enabled '1'", "option enabled '0'", 1)
        before_fstab = 'config '.join(parts)
        assert hashlib.sha256(before_fstab.encode()).hexdigest() == r['fstabBeforeSHA256']
        current = sections(fstab)
        for section in sections(before_fstab):
            assert section in current, 'existing fstab section changed'
            current.remove(section)
        check('all existing startup sections retained and exactly one ordinary UUID/path auto-mount added', len(current) == 1 and all(token in current[0] for token in [root['volume']['fsUUID'], mount, 'ext4']) and ['option', 'enabled', '1'] in json.loads(current[0])['options'])
        report['protectedProof'] = m.remote(r['protectedProofCommand'])
        check('release/point histories original enable/release tasks base/peer data and ROM retained byte for byte', report['protectedProof'] == r['protectedProofBefore'])
        if previous:
            def identity(v):
                return {lv['lv_uuid']: {k: lv[k] for k in ['origin_uuid', 'thin_id', 'lv_size', 'vg_uuid']} for group in v['report'] for lv in group['lv']}
            check('new boot retained identical data native metadata identities config registry and original mount task', report['fileProof'] == previous['fileProof'] and report['fstabSHA256'] == previous['fstabSHA256'] and report['registry'] == previous['registry'] and identity(metadata) == identity(previous['nativeMetadata']))
        report['status'] = 'passed-released-ext4-ordinary-mount-native-proof'
        save()
    except BaseException as exc:
        report['status'], report['error'] = 'failed-preserve-original-data-mount-and-release-tasks', str(exc)
        save()
        raise
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'applyCount': 0, 'bootId': report['bootId']}))


if __name__ == '__main__':
    main()
