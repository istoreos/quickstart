#!/usr/bin/env python3
"""Real aborted HTTP reads must not publish shared unavailable inventory."""
import argparse
import importlib.util
import json
from pathlib import Path
import socket
import subprocess
import time
from storage_native_readiness import native_fixture


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for key in ['private-helper', 'started', 'private-session', 'out']:
        p.add_argument('--' + key, type=Path, required=True)
    p.add_argument('--boot-id', required=True)
    p.add_argument('--transport', choices=['luci', 'unix'], default='luci')
    a = p.parse_args();v = json.loads(a.started.read_text());native_fixture(v)
    assert v.get('deploymentKind') == 'manual-payload'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == str(v['sshPort'])
    private = json.loads(a.private_session.read_text())
    sid = private['sid']
    a.out.mkdir(exist_ok=False)
    r = {'status': 'pending', 'transport': a.transport, 'SDKQualified': False, 'storageApplyCount': 0, 'rebootRequests': 0, 'trials': [], 'checks': []}
    def save(): (a.out / 'review.json').write_text(json.dumps(r, ensure_ascii=False, indent=2) + '\n')
    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /proc/sys/kernel/random/boot_id').splitlines() == [v['dmi'], a.boot_id]
        assert sorted(x.strip() for x in m.remote('cat /sys/class/block/nvme0n1/device/serial; cat /sys/class/block/nvme1n1/device/serial').splitlines()) == sorted([v['batchSerial'], v['uiSerial']])
    def proof(): return m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/root-base-generation.json')
    # Authentication travels on SSH stdin, never argv, reports or source.
    def unix_get(timeout):
        config = ''.join('header = ' + json.dumps(name + ': ' + value) + '\n' for name, value in [('X-Forwarded-Sid', sid), ('X-Forwarded-Token', private['token'])])
        command = "curl --config - --silent --show-error --max-time " + str(timeout) + " --unix-socket /var/run/quickstart/http.sock 'http://localhost/cgi-bin/luci/istore/storage/v1/inventory/?refresh=1'"
        return subprocess.run([*m.SSH, command], input=config, text=True, capture_output=True, timeout=40)
    try:
        fence();r['proofBefore'] = proof();tasks = m.api('tasks/')
        r['tasksBefore'] = sorted((t['id'], t['state']) for t in tasks)
        exercised = 0
        if a.transport == 'unix':
            at = time.monotonic();observed = unix_get(30);duration = time.monotonic() - at
            assert observed.returncode == 0 and json.loads(observed.stdout)['success'] == 0, 'native socket requires the existing valid session; no auth bypass'
            delays = [round(max(.01, duration * ratio), 3) for ratio in [.35, .60, .80]]
            r['nativeFullReadSeconds'] = duration
        else:
            delays = [.05, .15, .30]
        for delay in delays:
            fence();before = m.api('inventory/?refresh=1');assert before['readState'] == 'fresh'
            if a.transport == 'unix':
                aborted = unix_get(delay)
                assert aborted.returncode in [0, 28], 'unexpected native read failure; preserve scene'
                peek = aborted.stdout.encode()
                timed_out = aborted.returncode == 28
            else:
                conn = socket.create_connection(('127.0.0.1', v['webPort']), timeout=5)
                try:
                    conn.sendall(('GET /cgi-bin/luci/istore/storage/v1/inventory/?refresh=1 HTTP/1.1\r\nHost: 127.0.0.1:' + str(v['webPort']) + '\r\nCookie: sysauth_http=' + sid + '\r\nConnection: close\r\n\r\n').encode())
                    time.sleep(delay)
                    try: peek = conn.recv(1 << 20, socket.MSG_PEEK | socket.MSG_DONTWAIT)
                    except BlockingIOError: peek = b''
                    conn.shutdown(socket.SHUT_RDWR)
                finally: conn.close()
                timed_out = delay >= .15
            time.sleep(1)
            after = m.api('inventory/')
            same = before['sampledAt'] == after['sampledAt']
            entry = {'abortAfterSeconds': delay, 'bytesReceivedBeforeAbort': len(peek), 'resultReceivedBeforeAbort': b'"result"' in peek, 'beforeSampledAt': before['sampledAt'], 'afterSampledAt': after['sampledAt'], 'state': after['readState'], 'sources': after['sources'], 'originalCacheRetained': same}
            r['trials'].append(entry);save()
            assert after['readState'] == 'fresh', 'canceled read poisoned next real caller'
            entry['clientTimedOut'] = timed_out
            if same and not entry['resultReceivedBeforeAbort'] and timed_out:
                exercised += 1
        assert exercised > 0, 'no mid-request canceled cache window observed; do not count as verified'
        r['checks'].append('real mid-request disconnect retains original fresh sample for next caller')
        fence();r['proofAfter'] = proof();assert r['proofAfter'] == r['proofBefore']
        assert sorted((t['id'], t['state']) for t in m.api('tasks/')) == r['tasksBefore']
        r['checks'].append('same boot configuration and original tasks; no storage write or reboot')
        r.update(status='passed-installed-manual-inventory-cancellation-only', exercisedWindows=exercised)
        save();print(json.dumps({'status': r['status'], 'exercisedWindows': exercised, 'checks': len(r['checks'])}))
    except BaseException as exc:
        r.update(status='stopped-preserve-manual-cancellation-scene', error=str(exc).replace(sid, '[redacted]'));save();raise


if __name__ == '__main__':main()
