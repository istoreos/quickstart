#!/usr/bin/env python3
"""Bound read-only core gates to the two preserved VM boots and exact task bytes."""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex

ROOT = Path('docs/product/storage-production-20261130/core-closure-20261207')
TARGETS = {'outer': ('/tmp/qs-storage-api-30-7-private.py', '7ac53dfb-fadd-44f2-812d-a7cd822284e0'),
           'dedicated': ('/tmp/qs-manual-r3-api-private.py', 'f74a0060-2bc1-4705-83de-d9714f9e9cbf')}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('name')
    p.add_argument('phase', choices=['before', 'after'])
    args = p.parse_args()
    assert re.fullmatch('[a-z0-9-]{1,40}', args.name)
    private_path = Path('/tmp/qs-core-'+args.name+'-proof-private.json')
    destination = ROOT/(args.name+'-'+args.phase+'.json')
    assert not destination.exists()
    prior = json.loads(private_path.read_text()) if args.phase == 'after' else None
    values, public = {}, {}
    for name, (helper, boot) in TARGETS.items():
        spec = importlib.util.spec_from_file_location('private_'+name, helper)
        m = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(m)
        assert m.remote('cat /proc/sys/kernel/random/boot_id').strip() == boot
        if args.phase == 'before':
            m.create(boot)
        installed = json.loads((ROOT/('owner-Web-install-'+name+'-r1/review.json')).read_text())
        paths = ['/usr/sbin/quickstart', '/usr/libexec/quickstart-storage-guard', '/usr/share/quickstart/MANIFEST',
                 '/usr/lib/lua/luci/view/quickstart/main.htm']+['/www/luci-static/quickstart/'+x for x in installed['files']]
        commands = {'installed': 'sha256sum '+shlex.join(paths), 'mounts': 'cat /proc/self/mountinfo',
                    'tasks': 'sha256sum /etc/quickstart/storage/tasks/*.json',
                    'configuration': 'sha256sum /etc/config/network /etc/config/dhcp /etc/config/firewall /etc/config/dockerd /etc/config/fstab; for f in /etc/quickstart/storage/*.json /etc/quickstart/sandbox/*.json; do case "$f" in */attention.json) continue;; esac; test ! -f "$f" || sha256sum "$f"; done'}
        facts = {k: m.remote(command) for k, command in commands.items()}
        values[name] = facts
        unchanged = {k: facts[k] == prior[name][k] for k in facts} if prior else None
        public[name] = {'bootId': boot, 'taskCount': len(facts['tasks'].splitlines()), 'unchanged': unchanged,
                        'sha256': {k: hashlib.sha256(v.encode()).hexdigest() for k, v in facts.items()}}
    if args.phase == 'before':
        fd = os.open(private_path, os.O_CREAT|os.O_EXCL|os.O_WRONLY, 0o600)
        with os.fdopen(fd, 'w') as f:
            json.dump(values, f)
            f.flush()
            os.fsync(f.fileno())
    passed = not prior or all(all(x['unchanged'].values()) for x in public.values())
    result = {'status': 'passed-readonly-preservation' if prior and passed else 'captured-readonly-baseline' if passed else 'failed-preserve-evidence',
              'machines': public, 'monitoringScope': 'attention sampler excluded; root/point/maintenance intent and task bytes are protected',
              'storageWrites': 0, 'reboots': 0}
    destination.write_text(json.dumps(result, indent=2)+'\n')
    assert passed, 'protected facts changed; inspect field names in public evidence'
    print(json.dumps({'status': result['status'], 'phase': args.phase, 'taskCounts': {k:v['taskCount'] for k,v in public.items()}}))


if __name__ == '__main__':
    main()
