#!/usr/bin/env python3
"""Fixed M4f COW-only base-content fence checks; never creates a snapshot."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--guard', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    assert helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130'
    assert helper.remote('cat /sys/class/block/nvme0n1/device/serial').strip() == 'QS-M4E-ROOT-20261130'
    boot = helper.remote('cat /proc/sys/kernel/random/boot_id').strip()
    helper.create(boot)
    status = helper.api('sandbox/')
    assert status['state'] == 'running' and status['current']['uuid'] == '6ae799ce-0133-4061-8f20-a7b9433762e4'
    assert status['association']['taskId'] == '880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be'
    directory = '/tmp/qs-m4f-base-proof-20261130'
    helper.remote('test ! -e ' + directory + ' && test ! -L ' + directory + ' && mkdir -m 700 ' + directory)
    subprocess.run(['scp', '-O', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24072', str(args.guard), 'root@127.0.0.1:' + directory + '/guard'], check=True)
    helper.remote('chmod 755 ' + directory + '/guard')
    control = '/overlay/upper/etc/quickstart/storage/m4f-base-fence-control'
    base = '/overlay/upper/root/qs-m4f-base-fence'
    helper.remote('test ! -e ' + control + ' && test ! -L ' + control + ' && test ! -e ' + base + ' && test ! -L ' + base)
    args.out.mkdir(parents=True, exist_ok=False)
    report = {'status': 'running', 'boot': boot, 'checks': [], 'samples': []}
    created = []

    def check(name, good):
        assert good, name
        report['checks'].append(name)

    def sample(label):
        start = time.monotonic()
        identity = json.loads(helper.remote(directory + '/guard root-sandbox-base-proof'))
        report['samples'].append({'label': label, 'seconds': round(time.monotonic() - start, 3), 'identity': identity})
        return identity

    try:
        task_ids = sorted(t['id'] for t in helper.api('tasks/'))
        before = sample('before')
        helper.remote('umask 077 && printf %s ' + shlex.quote('owned M4f control fixture') + ' > ' + control)
        created.append(control)
        after_control = sample('after-control-write')
        check('necessary external control content does not alter base identity', before == after_control)
        helper.remote('umask 077 && printf %s ' + shlex.quote('owned M4f base fixture before') + ' > ' + base + ' && chmod 640 ' + base)
        created.append(base)
        with_file = sample('base-file-created')
        check('same firmware and base UUID cannot hide changed lower content', before['firmwareId'] == with_file['firmwareId'] and before['baseUuid'] == with_file['baseUuid'] and before['digest'] != with_file['digest'])
        helper.remote('printf %s ' + shlex.quote('owned M4f base fixture after') + ' > ' + base)
        changed = sample('base-file-changed')
        check('in-place content change invalidates old base digest', changed['digest'] != with_file['digest'])
        helper.remote('chmod 600 ' + base)
        changed_mode = sample('base-mode-changed')
        check('permission change invalidates otherwise equal content', changed_mode['digest'] != changed['digest'])
        helper.remote('test -f ' + base + ' && test ! -L ' + base + ' && rm ' + base)
        created.remove(base)
        restored = sample('owned-base-file-removed')
        check('removing only the owned test file restores original content identity', restored == before)
        helper.remote('test -f ' + control + ' && test ! -L ' + control + ' && rm ' + control)
        created.remove(control)
        check('root sentinel and mode remain intact', helper.remote('sha256sum /root/qs-m4e-resume-preserved').split()[0] == 'ec1023fadbfbe9d4e55ef6cc7e436f7889cb8f92a9637cb6bc489b25e0c4aea1' and helper.remote('stat -c "%a:%u:%g" /root/qs-m4e-resume-preserved').strip() == '640:0:0')
        check('no new task and no root switch occurred', sorted(t['id'] for t in helper.api('tasks/')) == task_ids and helper.api('sandbox/')['bootId'] == boot)
        check('root recovery actions remain closed', bool(helper.api('sandbox/')['pointReason']))
        report['status'] = 'passed'
    except Exception as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        # Keep failed fixture state for inspection instead of hiding it with
        # unconditional cleanup or touching a pre-existing file.
        report['retainedOwnedTestFiles'] = created
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'samples': len(report['samples'])}))


if __name__ == '__main__':
    main()
