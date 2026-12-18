#!/usr/bin/env python3
"""One native delete-only diagnostic on the owned extra2 COW VM5."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess


def sha(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--concurrent-after-success', type=Path)
    p.add_argument('--quiescent-after-refusal', type=Path)
    p.add_argument('--binary', type=Path, required=True)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--deployment', type=Path, required=True)
    p.add_argument('--preparation', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    d = json.loads(a.deployment.read_text())
    prep = json.loads(a.preparation.read_text())
    assert d['status'] == 'passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort'] == 26672
    assert prep['status'] == 'passed-copied-fixture-release-through-eight-existing-tasks'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p') + 1] == '26672'
    assert [v.strip() for v in m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id\ncat /sys/class/block/nvme0n1/device/serial').splitlines()] == ['QS-M5-GPT-20261202', d['bootId'], 'QS-M5-GPT-BATCH']
    assert not (a.concurrent_after_success and a.quiescent_after_refusal)
    suffix = '-concurrent' if a.concurrent_after_success else '-quiescent' if a.quiescent_after_refusal else ''
    assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /tmp/qs-m5-delete-readback-used'+suffix+' && echo ready').strip() == 'ready'
    if a.concurrent_after_success:
        prior = json.loads(a.concurrent_after_success.read_text())
        assert prior['status'] == 'diagnostic-completed' and prior['commands'] == 64 and prior['terminal'][0]['state'] == 'succeeded'
        assert m.remote('pidof quickstart || true').strip() == ''
    else:
        s = m.api('inventory/?refresh=1')
        parts = [v for v in s['resources'] if v['kind'] == 'partition' and d['batchDisk']['id'] in v['parents']]
        assert len(parts) == 128 and all(not v['mounts'] for v in parts)
    for entry in ([] if a.concurrent_after_success else prep['acceptances']):
        old = m.api('task-by-key/?key=' + entry['key'])
        assert old['state'] == 'found' and old['task']['id'] == entry['taskId'] and old['task']['state'] == 'succeeded'
    a.out.mkdir(exist_ok=False)
    r = {'status': 'diagnostic-not-started', 'bootId': d['bootId'], 'port': 26672, 'binarySHA256': sha(a.binary), 'productionCandidate': d['commit'], 'deleteLimit': 64, 'concurrentSampler': bool(a.concurrent_after_success), 'formatCount': 0, 'rebootCount': 0}
    def save():
        (a.out / 'review.json').write_text(json.dumps(r, indent=2) + '\n')
    save()
    if a.quiescent_after_refusal:
        prior = json.loads(a.quiescent_after_refusal.read_text())
        trace = [json.loads(line) for line in (a.quiescent_after_refusal.parent / 'trace.jsonl').read_text().splitlines()]
        assert prior['commands'] == 0 and not prior['terminal'] and not any(v['event'] == 'accepted' for v in trace)
        error = (a.quiescent_after_refusal.parent / 'stderr.txt').read_text()
        assert 'PROCESS_BUSY:' in error and 'parent="quickstart"' in error
        r['quiescentAfterPreflightRefusal'] = True
        r['controlBeforeServiceStop'] = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
        m.remote('/etc/init.d/quickstart stop')
        assert m.remote('pidof quickstart || true').strip() == ''
        assert r['controlBeforeServiceStop'] == m.remote('sha256sum /etc/config/fstab /etc/config/dockerd /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/root-base-generation.json')
        save()
    scp = ['scp', '-O', *m.SSH[1:]]
    scp[scp.index('-p')] = '-P'
    scp.pop()
    remote = '/tmp/qs-m5-delete-readback-lab'
    subprocess.run([*scp, str(a.binary), 'root@127.0.0.1:' + remote], capture_output=True, check=True)
    assert m.remote('chmod 700 ' + remote + '\nsha256sum ' + remote).split()[0] == r['binarySHA256']
    r['status'] = 'one-shot-diagnostic-acceptance-unknown-never-replay'
    save()
    with (a.out / 'trace.jsonl').open('x') as output, (a.out / 'stderr.txt').open('x') as error:
        run = subprocess.run(m.SSH + [remote + ' delete-readback-probe'+suffix], stdout=output, stderr=error, timeout=2100)
    events = [json.loads(line) for line in (a.out / 'trace.jsonl').read_text().splitlines()]
    terminal = [v for v in events if v['event'] == 'terminal']
    commands = [v for v in events if v['event'] == 'command']
    r.update(status='diagnostic-completed' if run.returncode == 0 else 'diagnostic-red-preserve-original-task', exitCode=run.returncode, events=len(events), terminal=terminal, commands=len(commands), slowProbes=[v for v in events if v['event'] == 'probe' and (v['ms'] > 1000 or v['error'])])
    save()
    print(json.dumps({k:r[k] for k in ['status', 'exitCode', 'events', 'commands']}))
    raise SystemExit(run.returncode)


if __name__ == '__main__':
    main()
