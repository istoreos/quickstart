#!/usr/bin/env python3
"""Read legacy RAID and reject expired tickets; never submit real array writes."""
import argparse
import importlib.util
import json
from pathlib import Path
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument('--round', type=int, choices=[1,2,3], default=1)
ROUND = parser.parse_args().round
OUT = Path('docs/product/storage-production-20261130/api-contract-20261205') / ('native-legacy-raid' if ROUND == 1 else 'native-legacy-raid-r' + str(ROUND))
BOOT = 'f3429b87-f81b-4f98-92fa-38b52981b6de'


def main():
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    assert 'af3fa98e' in m.remote('/usr/sbin/quickstart version --more')
    session = json.loads(m.SESSION.read_text())
    OUT.mkdir(exist_ok=False)
    r = {'status': 'running', 'bootId': BOOT, 'storageApplyCount': 0, 'cases': []}
    proof = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/tasks/*.json; cat /proc/mdstat; lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT; cat /proc/self/mountinfo'
    before = m.remote(proof)

    def save():
        (OUT / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    try:
        for action in ['list', 'create/list', 'create', 'add', 'remove', 'recover', 'delete', 'autofix']:
            read = action in ['list', 'create/list']
            headers = {'Content-Type': 'application/json', 'Cookie': 'sysauth_http=' + session['sid']}
            if not read:
                # Deliberately invalid metadata, not a real execution receipt.
                # Malformed JSON also prevents fallback legacy planning if CGI
                # unexpectedly drops the header; no valid destructive body is sent.
                headers['Authorization'] = 'QuickStart-Storage ' + '0' * 32 + '.' + '0' * 64
            req = urllib.request.Request('http://192.168.30.7/cgi-bin/luci/istore/raid/' + action + '/',
                                        data=None if read else b'{', headers=headers)
            with urllib.request.urlopen(req, timeout=60) as response:
                value = json.load(response)
                code = response.status
            error = value.get('error') or value.get('detail') or ''
            if read:
                assert value.get('success', 0) == 0 and not error
                assert isinstance(value['result']['disks' if action == 'list' else 'members'], list)
            else:
                assert value['success'] != 0 and error.startswith('CONFIRMATION_EXPIRED'), action
            r['cases'].append({'action': action, 'http': code, 'success': value.get('success', 0), 'successFieldPresent': 'success' in value, 'error': error,
                               'coverage': 'read-success' if read else 'expired-ticket-transport-refusal'})
            save()
        assert m.remote(proof) == before
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        r.update(status='passed-native-legacy-RAID-read-and-ticket-refusal-only',
                 checks=['two original read APIs and all six write ticket transports',
                         'original task/configuration bytes, MD status, UUIDs, mount table and boot unchanged'],
                 unverified=['no array exists on this reset VM; positive RAID lifecycle is not verified here'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-legacy-RAID-evidence', error=str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'cases': len(r['cases']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
