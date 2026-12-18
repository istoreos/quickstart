#!/usr/bin/env python3
"""Read-only native UI evidence, with only sampledAt excluded from monitoring semantics."""
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import sys


def module(name, filename):
    spec = importlib.util.spec_from_file_location(name, filename)
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


def main():
    assert len(sys.argv) == 3 and sys.argv[2] in ['before', 'after']
    out, phase = Path(sys.argv[1]), sys.argv[2]
    assert out.is_dir() and not (out / (phase + '.json')).exists()
    native = module('private', '/tmp/qs-storage-api-30-7-private.py')
    deployment = module('deployment', 'scripts/ops/storage-ui-paired-install-20261205.py')
    paired = Path('docs/product/storage-production-20261130/ui-coverage-20261205/installed-r1')
    expected_files = json.loads((paired / 'deploy/review.json').read_text())['files']
    paths = ['/usr/sbin/quickstart', '/usr/libexec/quickstart-storage-guard', '/usr/share/quickstart/MANIFEST']
    paths += ['/www/luci-static/quickstart/' + name for name in expected_files]
    protected = native.remote(deployment.PROTECTED)
    attention_path = '/etc/quickstart/storage/attention.json'
    hashes = dict((line.split()[1], line.split()[0]) for line in protected.splitlines())
    attention_hash = hashes.pop(attention_path)
    attention = json.loads(native.remote('cat ' + attention_path))
    sampled_at = attention.pop('sampledAt')
    tasks = native.api('tasks/')
    assert len(tasks) == 30 and all(task['state'] in ['succeeded', 'failed', 'cancelled'] for task in tasks)
    r3 = module('private_r3', '/tmp/qs-manual-r3-api-private.py')
    r3proof = r3.remote('cat /proc/sys/kernel/random/boot_id\nsha256sum /etc/config/fstab /etc/config/dockerd /etc/quickstart/storage/system-volumes.json /etc/quickstart/storage/docker.json /etc/quickstart/storage/tasks/*.json\ncat /proc/self/mountinfo')
    result = {'bootId': native.remote('cat /proc/sys/kernel/random/boot_id').strip(),
              'protectedHashes': hashes, 'installedHashes': native.remote('sha256sum ' + ' '.join(map(shlex.quote, paths))),
              'mountinfo': native.remote('cat /proc/self/mountinfo'), 'blockState': native.remote(deployment.BLOCKS),
              'service': json.loads(native.remote(deployment.SERVICE)), 'taskStates': {task['id']: task['state'] for task in tasks},
              'attentionSemanticsSHA256': hashlib.sha256(json.dumps(attention, sort_keys=True).encode()).hexdigest(),
              'r3ProofSHA256': hashlib.sha256(r3proof.encode()).hexdigest()}
    assert result['bootId'] == deployment.BOOT
    expected_r3 = json.loads((paired / 'final-preservation.json').read_text())['r3ProofSHA256']
    assert result['r3ProofSHA256'] == expected_r3
    if phase == 'after':
        before = json.loads((out / 'before.json').read_text())['facts']
        assert before == result, 'read-only verification changed protected facts; preserve evidence and stop'
    record = {'status': 'captured-readonly-baseline' if phase == 'before' else 'passed-exact-readonly-preservation',
              'facts': result, 'monitoring': {'sha256': attention_hash, 'sampledAt': sampled_at,
              'normalization': 'Only sampledAt is excluded; all other monitoring semantics must match.'},
              'resources': native.remote('free -k\ndf -Pk /tmp /overlay'), 'storageApplyCount': 0, 'rebootRequests': 0}
    (out / (phase + '.json')).write_text(json.dumps(record, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': record['status'], 'tasks': len(tasks), 'nativeWebFiles': len(expected_files), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
