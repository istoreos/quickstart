#!/usr/bin/env python3
"""Prove legacy header forwarding with rejected requests, never a storage plan."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import secrets
import urllib.request
from storage_native_readiness import native_fixture


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for name in ['started', 'private-helper', 'private-prepare', 'private-session', 'out']:
        p.add_argument('--' + name, type=Path, required=True)
    a = p.parse_args()
    v = json.loads(a.started.read_text())
    native_fixture(v)
    assert v['deploymentKind'] == 'manual-payload' and v['fixtureRevision'] == 3
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    before = m.remote('sha256sum /etc/quickstart/storage/tasks/*.json /etc/config/fstab /etc/config/dockerd')
    private = json.loads(a.private_prepare.read_text())
    # Labels are private; require the chosen key already has a durable accepted task.
    entries = [x for x in private.values() if isinstance(x, dict) and x.get('key')]
    assert entries
    key = entries[0]['key']
    assert m.api('task-by-key/?key=' + key)['state'] == 'found'
    secret = json.loads(a.private_session.read_text())
    a.out.mkdir(exist_ok=False)
    r = {'status': 'running', 'storageApplyCount': 0, 'SDKQualified': False, 'responses': []}
    for label, supplied in [('existing-key-different-body', key), ('unissued-confirmation', secrets.token_hex(16))]:
        req = urllib.request.Request('http://127.0.0.1:' + str(v['webPort']) + '/cgi-bin/luci/istore/raid/create/', data=b'{}', headers={'Cookie': 'sysauth_http=' + secret['sid'], 'Content-Type': 'application/json', 'Idempotency-Key': supplied, 'X-Storage-Confirmation': '0' * 64, 'Authorization': 'QuickStart-Storage ' + supplied + '.' + '0' * 64})
        with urllib.request.urlopen(req, timeout=60) as stream:
            result = json.load(stream)
        r['responses'].append({'case': label, 'response': result})
        assert result['success'] != 0
        code = json.dumps(result)
        assert ('IDEMPOTENCY_CONFLICT' in code if label.startswith('existing') else 'CONFIRMATION' in code), result
    assert before == m.remote('sha256sum /etc/quickstart/storage/tasks/*.json /etc/config/fstab /etc/config/dockerd')
    r.update(status='passed-real-gateway-header-rejections-only', taskAndConfigProofSHA256=hashlib.sha256(before.encode()).hexdigest())
    (a.out / 'review.json').write_text(json.dumps(r, indent=2) + '\n')
    print(json.dumps({'status': r['status'], 'checks': len(r['responses']), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
