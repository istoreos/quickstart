#!/usr/bin/env python3
"""Native 30.7 route/auth/schema matrix without destructive requests or notifications."""
import importlib.util
import json
import os
from pathlib import Path
import secrets
import argparse
import urllib.error
import urllib.request
from storage_api_schema import Contract

parser = argparse.ArgumentParser()
parser.add_argument('--round', type=int, choices=[1, 2, 3], default=1)
ROUND = parser.parse_args().round
OUT = Path('docs/product/storage-production-20261130/api-contract-20261205') / ('native-matrix' if ROUND == 1 else 'native-matrix-r' + str(ROUND))
BOOT = 'f3429b87-f81b-4f98-92fa-38b52981b6de'
HOST = 'http://192.168.30.7'
BASE = '/cgi-bin/luci/istore/storage/v1/'


def main():
    spec = importlib.util.spec_from_file_location('private', '/tmp/qs-storage-api-30-7-private.py')
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
    assert ('120a74b4' if ROUND == 1 else 'af3fa98e') in m.remote('/usr/sbin/quickstart version --more')
    m.create(BOOT)
    session = json.loads(m.SESSION.read_text())
    contract = Contract()
    OUT.mkdir(exist_ok=False)
    r = {'status': 'running', 'target': HOST, 'bootId': BOOT, 'storageApplyCount': 0,
         'notificationSendCount': 0, 'controlTaskCount': 0, 'cases': [], 'checks': []}

    def save():
        (OUT / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')

    def request(method, path, data=None, authenticated=True):
        headers = {'Content-Type': 'application/json'}
        if authenticated:
            headers['Cookie'] = 'sysauth_http=' + session['sid']
        req = urllib.request.Request(HOST + path, data=data, headers=headers, method=method)
        try:
            stream = urllib.request.urlopen(req, timeout=180)
        except urllib.error.HTTPError as e:
            stream = e
        with stream:
            value = json.load(stream)
            code = stream.status
        contract.response(method, path.split('?')[0], value)
        return code, value

    def summary(pair):
        code, value = pair
        return {'http': code, 'success': value.get('success'),
                'error': (value.get('error') or value.get('detail') or '')[:250]}

    proof = 'sha256sum /etc/config/fstab /etc/config/dockerd /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/quickstart/home-layout.json /etc/quickstart/home-launcher.json'
    before = m.remote(proof)
    blocks = m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT')
    mounts = m.remote('cat /proc/self/mountinfo')
    try:
        _, tasks = request('GET', BASE + 'tasks/')
        assert tasks['result'] == []
        _, attention = request('GET', BASE + 'attention/')
        assert attention['result']['channel']['enabled'] is False, 'do not test a configured outbound notification channel'
        for path, operations in contract.spec['paths'].items():
            for method, operation in operations.items():
                method = method.upper()
                denied = request(method, path, b'{' if method == 'POST' else None, False)
                assert denied[1]['success'] == -1001, 'root-cookie authentication did not refuse'
                query = ''
                if path.endswith('/task/'):
                    query = '?id=' + '0' * 64
                elif path.endswith('/task-by-key/'):
                    query = '?key=contract-unaccepted-readonly'
                elif path.endswith('/raid/replacement/'):
                    query = '?array=contract-missing&candidate=contract-missing'
                value = request(method, path + query, b'{' if method == 'POST' else None)
                if method == 'POST':
                    assert value[1]['success'] != 0, 'malformed request unexpectedly succeeded'
                result = value[1].get('result')
                case = {'method': method, 'path': path, 'authenticationRefusal': summary(denied),
                        'authenticated': summary(value), 'coverage': 'success-read' if value[1].get('success') == 0 else 'parameter-or-capability-refusal'}
                if isinstance(result, dict):
                    case['state'] = result.get('state', result.get('readState'))
                    case['reason'] = result.get('reason')
                r['cases'].append(case)
                save()
        assert len(r['cases']) == 59
        r['checks'].append('all 59 routes: real root-cookie denial and authenticated response/error schema')
        # This reserves only a new test receipt, never executes a storage command.
        private = Path('/tmp/qs-storage-api-matrix-private.json')
        key = secrets.token_hex(16)
        fd = os.open(private, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump({'key': key, 'state': 'acceptance-unknown-query-only'}, f)
            f.flush()
            os.fsync(f.fileno())
        r['controlTaskCount'] = 1
        save()
        _, cancel = request('POST', BASE + 'submission/cancel/', json.dumps({'key': key}).encode())
        assert cancel['success'] == 0
        task = cancel['result']
        assert task['state'] == 'failed' and task['error'].startswith('SUBMISSION_CANCELLED')
        task_hash = m.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json')
        _, again = request('POST', BASE + 'submission/cancel/', json.dumps({'key': key}).encode())
        _, lookup = request('GET', BASE + 'task-by-key/?key=' + key)
        _, direct = request('GET', BASE + 'task/?id=' + task['id'])
        assert again['result'] == task and direct['result'] == task
        assert lookup['result']['state'] == 'found' and lookup['result']['task'] == task
        assert m.remote('sha256sum /etc/quickstart/storage/tasks/' + task['id'] + '.json') == task_hash
        r['controlTask'] = {'id': task['id'], 'state': task['state'], 'error': task['error'], 'fileSHA256': task_hash.split()[0]}
        r['checks'].append('one cancellation tombstone, same original receipt/task bytes across repeat and both lookups')
        assert m.remote(proof) == before and m.remote('cat /proc/self/mountinfo') == mounts
        assert m.remote('lsblk -b -J -o NAME,PATH,TYPE,SIZE,FSTYPE,UUID,MOUNTPOINT') == blocks
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == BOOT
        r['checks'].append('existing data/configuration, complete mount table, block UUIDs and boot unchanged')
        r.update(status='passed-native-59-route-contract-matrix-only', protectedProof=before,
                 unverified=['this matrix does not prove positive destructive/apply workflows', 'old ROM root startup/recovery unsupported', 'no external notification is configured or sent'])
        save()
    except BaseException as e:
        r.update(status='stopped-preserve-native-matrix-and-original-receipt', error=str(e))
        save()
        raise
    print(json.dumps({'status': r['status'], 'operations': len(r['cases']), 'checks': len(r['checks']), 'storageApplyCount': 0, 'controlTaskCount': 1}))


if __name__ == '__main__':
    main()
