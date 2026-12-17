#!/usr/bin/env python3
"""Real same-pool volume gate, fenced to the disposable M4 final COW guest."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time
import urllib.request

BOOT = '67b4a852-94a5-4fae-bf13-b590b9a18e4b'
ROOT_TASK = '537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf'
POOL = 'lv:c0Ef6b-mH9O-65Rc-tZzg-ECQS-jVF1-gCrbNi'
ROOT_LV = 'lv:Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7'
CONTROL = '/overlay/upper/etc/quickstart/sandbox/root.json'


def main():
    global BOOT, ROOT_TASK, POOL, ROOT_LV
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', type=Path, required=True)
    parser.add_argument('--fixture', choices=('final', 'points'), default='final')
    args = parser.parse_args()
    points = args.fixture == 'points'
    dmi, serial = 'QS-M4-EXTRA1-FINAL-20261130', 'QS-M4-ROOT-20261130'
    mount = '/mnt/m4c-data'
    key_prefix = 'm4c-peer-'
    if points:
        BOOT = 'c314b144-f2e3-4fcf-ac96-df266564d191'
        ROOT_TASK = '880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be'
        POOL = 'lv:uqAfK5-Ry5C-UpY3-9JZa-QTqc-Kv9P-TpyJro'
        ROOT_LV = 'lv:1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3'
        dmi, serial = 'QS-M4-POINTS-20261130', 'QS-M4E-ROOT-20261130'
        mount, key_prefix = '/mnt/m4f-points-data', 'm4f-points-peer-'
    args.out.mkdir(parents=True, exist_ok=False)
    session = json.loads(Path(os.environ['QS_M4_SESSION']).read_text())
    ssh = ['ssh', '-o', 'ConnectTimeout=5', '-i', os.environ['QS_M4_SSH_KEY'],
           '-o', 'UserKnownHostsFile=' + os.environ['QS_M4_KNOWN_HOSTS'],
           '-o', 'StrictHostKeyChecking=yes', '-p', '24072', 'root@127.0.0.1']
    report = {'status': 'running', 'fixture': args.fixture, 'checks': [], 'tasks': []}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, value):
        if not value:
            raise AssertionError(name)
        report['checks'].append(name)
        save()

    def remote(command):
        return subprocess.check_output(ssh + [command], timeout=30).decode().strip()

    def call(path, data=None):
        body = None if data is None else json.dumps(data, ensure_ascii=False).encode()
        req = urllib.request.Request('http://127.0.0.1:24080/cgi-bin/luci/istore/' + path, data=body,
                                     headers={'Cookie': 'sysauth_http=' + session['sid'], 'Content-Type': 'application/json'})
        with urllib.request.urlopen(req, timeout=90) as response:
            result = json.load(response)
        if result.get('success') != 0:
            raise RuntimeError(result.get('detail') or result.get('error') or 'request refused')
        return result['result']

    def api(path, data=None):
        return call('storage/v1/' + path, data)

    def apply(draft, key):
        preview = api('lvm/plans/', {'operations': [draft]})
        payload = {'plan': preview['plan'], 'idempotencyKey': key,
                   'acknowledged': True, 'confirmation': preview['confirmation']}
        task = api('layout/apply/', payload)
        report['tasks'].append({'id': task['id'], 'key': key, 'state': task['state']})
        save()  # Accepted identity is durable before the next query.
        check('same key returns original ' + draft['kind'], api('layout/apply/', payload)['id'] == task['id'])
        deadline = time.monotonic() + 90
        while task['state'] in ('queued', 'running') and time.monotonic() < deadline:
            time.sleep(1)
            task = api('task/?id=' + task['id'])
        report['tasks'][-1] = {'id': task['id'], 'key': key, 'state': task['state'], 'steps': task['steps'], 'error': task.get('error')}
        save()
        check('actual task succeeded: ' + draft['kind'], task['state'] == 'succeeded')

    try:
        check('exact final disposable guest boot, DMI and NVMe', remote('cat /proc/sys/kernel/random/boot_id') == BOOT and
              remote('cat /sys/class/dmi/id/product_serial') == dmi and
              remote('cat /sys/class/block/nvme0n1/device/serial') == serial)
        root_before = remote('cat ' + CONTROL)
        root = json.loads(root_before)
        point_journal = remote('cat /overlay/upper/etc/quickstart/storage/root-points.json') if points else None
        if points:
            records = json.loads(point_journal)['records']
            check('completed and unknown root point evidence retained before peer writes', len(records) == 4 and
                  sum(r['point']['state'] == 'available' for r in records) == 3 and
                  sum(r['point']['state'] == 'unverified' and r['point']['consistency'] == 'unknown' for r in records) == 1)
        check('original active root association retained', root['phase'] == 'active' and root['taskId'] == ROOT_TASK and root['observedBootId'] == BOOT)
        inventory = api('inventory/?refresh=1')
        original_ids = {r['id'] for r in inventory['resources'] if r['kind'] == 'lv'}
        pool = next(r for r in inventory['resources'] if r['id'] == POOL)
        check('verified shared pool retains inherited root protection', pool['protected'] and pool['owner'] == 'system')
        apply({'kind': 'create-system-volume', 'resourceId': POOL, 'bytes': '134217728', 'name': 'M4 同池独立数据',
               'initialization': 'mount', 'mountPoint': mount, 'autoMount': True}, key_prefix + 'create-20261130-r1')
        inventory = api('inventory/?refresh=1')
        peers = [r for r in inventory['resources'] if r['kind'] == 'lv' and r['id'] not in original_ids]
        check('one new ordinary generic LV beside root', len(peers) == 1 and peers[0]['details']['systemVolumePurpose'] == 'generic' and not peers[0]['protected'])
        peer = peers[0]
        fs = next(r for r in inventory['resources'] if r['kind'] == 'filesystem' and r['parents'] == [peer['id']])
        check('new EXT4 has exact independent mount', fs['mounts'] == [mount] and fs['identity']['uuid'] != root['volume']['fsUUID'])
        report['peer'] = {'resourceId': peer['id'], 'filesystemId': fs['id'], 'lvUuid': peer['identity']['uuid'], 'fsUuid': fs['identity']['uuid'], 'mountPoint': mount}
        save()
        check('sentinel absent before owned creation', remote('test ! -e ' + mount + '/m4c-sentinel && echo absent') == 'absent')
        remote("printf 'QuickStart M4 independent data\n' > " + mount + "/m4c-sentinel && chmod 640 " + mount + "/m4c-sentinel && sync")
        proof_command = 'sha256sum ' + mount + '/m4c-sentinel; stat -c "%a %u %g" ' + mount + '/m4c-sentinel'
        proof_before = remote(proof_command)
        apply({'kind': 'unmount-system-volume', 'resourceId': peer['id']}, key_prefix + 'unmount-20261130-r1')
        snapshot = api('inventory/?refresh=1')
        check('normal unmount actually removed mount', next(r for r in snapshot['resources'] if r['id'] == fs['id'])['mounts'] == [])
        apply({'kind': 'mount-system-volume', 'resourceId': peer['id'], 'mountPoint': mount, 'autoMount': True}, key_prefix + 'remount-20261130-r1')
        snapshot = api('inventory/?refresh=1')
        actual_fs = next(r for r in snapshot['resources'] if r['id'] == fs['id'])
        check('remount retains actual file, mode and UUID', actual_fs['identity']['uuid'] == fs['identity']['uuid'] and actual_fs['mounts'] == [mount] and
              remote(proof_command) == proof_before)
        report['sentinel'] = proof_before
        for draft in [{'kind': 'unmount-system-volume', 'resourceId': ROOT_LV}, {'kind': 'delete-system-volume', 'resourceId': ROOT_LV},
                      {'kind': 'grow-system-volume', 'resourceId': ROOT_LV, 'bytes': '4362076160'}]:
            try:
                api('lvm/plans/', {'operations': [draft]})
            except RuntimeError as exc:
                reason = str(exc)
                check('generic root mutation refused: ' + draft['kind'], 'PROTECTED' in reason or 'SANDBOX_OWNED' in reason or 'RAW_VOLUME' in reason)
            else:
                raise AssertionError('generic root mutation admitted')
        # The unrelated owned peer also has its own protection; the expected
        # global owner denial must occur before any target-specific handler.
        for action in ['', '/commit', '/reset', '/exit']:
            try:
                call('nas/sandbox' + action, {'path': peer['currentPath']})
            except RuntimeError as exc:
                check('legacy global owner rejects nas/sandbox' + action, str(exc).startswith('SANDBOX_OWNED:'))
            else:
                raise AssertionError('legacy managed-root write admitted')
        status = api('sandbox/')
        check('root and control association untouched throughout peer operations', remote('cat ' + CONTROL) == root_before and
              status['state'] == 'running' and status['bootId'] == BOOT and status['association']['taskId'] == ROOT_TASK)
        if points:
            check('peer lifecycle does not mutate root point journal', remote('cat /overlay/upper/etc/quickstart/storage/root-points.json') == point_journal)
            check('live root file hash and attributes retained', remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1' and remote('stat -c %a:%u:%g /root/qs-m4e-resume-preserved') == '640:0:0')
        report['associationSHA256'] = hashlib.sha256(root_before.encode()).hexdigest()
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc).replace(session['sid'], '[redacted]')
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'tasks': len(report['tasks'])}))


if __name__ == '__main__':
    main()
