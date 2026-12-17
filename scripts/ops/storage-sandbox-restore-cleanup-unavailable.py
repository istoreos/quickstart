#!/usr/bin/env python3
"""Reconcile the existing restored v2 task with cleanup deliberately unavailable."""
import argparse
import hashlib
import importlib.util
import json
import subprocess
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--private-helper', required=True)
    parser.add_argument('--binary', type=Path, required=True)
    parser.add_argument('--round', choices=['r1', 'r2', 'r3'], required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    args.out.mkdir(exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-RESTORE-V2-20261201'
    assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == '5efdaab6-f8b8-4164-86fb-cf98aca3edf5'
    intent = json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-restore.json'))
    assert intent['phase'] == 'copied'
    assert intent['taskId'] == '64658be88a2347247cd76b98a7bdd3735829ef1bd095c9134d2416e168b8dd38'
    sha = hashlib.sha256(args.binary.read_bytes()).hexdigest()
    remote = '/tmp/qs-f3f-cleanup-unavailable-' + args.round
    m.remote('test ! -e ' + remote + ' && mkdir -m 700 ' + remote)
    subprocess.run(['scp', '-o', 'BatchMode=yes', '-o', 'HostKeyAlias=[127.0.0.1]:24072', '-i', '/tmp/qs-m3-guest-key', '-o', 'UserKnownHostsFile=/tmp/qs-m3-known-hosts', '-o', 'StrictHostKeyChecking=yes', '-P', '24372', str(args.binary), 'root@127.0.0.1:' + remote + '/recovery.test'], check=True, stdout=subprocess.DEVNULL)
    assert m.remote('chmod 700 ' + remote + '/recovery.test && sha256sum ' + remote + '/recovery.test').split()[0] == sha
    report = {'status': 'launching-one-reconciliation-fault-gate', 'binarySHA256': sha, 'invocations': 1, 'restoreSubmissions': 0, 'cleanupSubmissions': 0, 'rebootRequests': 0}
    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
    save()
    with (args.out / 'native.log').open('w') as log:
        completed = subprocess.run(m.SSH + ['QS_NATIVE_ROOT_CLEANUP=restored-v2-20261201-r1 ' + remote + '/recovery.test -test.run ^TestNativeRootRestoreCleanupUnavailable$ -test.v -test.timeout 150s'], stdout=log, stderr=subprocess.STDOUT, timeout=160)
    report['exitCode'] = completed.returncode
    report['status'] = 'passed-real-restore-fact-and-cleanup-pending' if completed.returncode == 0 else 'failed-original-task-observation-required'
    save()
    print(json.dumps(report))
    assert completed.returncode == 0


if __name__ == '__main__':
    main()
