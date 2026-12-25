#!/usr/bin/env python3
"""Check/repair fixed install parents only in the blank owned reset VM."""
import argparse
import importlib.util
import json
import shlex
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--cold-boot', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    p.add_argument('--config-protection', action='store_true')
    p.add_argument('--root-commit', action='store_true')
    a = p.parse_args()
    assert not (a.root_commit and a.config_protection)
    assert not a.out.exists()
    expected = json.loads(a.cold_boot.read_text())
    assert expected['status'] == 'passed-cold-boot-no-association'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    boot = expected['bootId']

    def fence():
        assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == (['QS-M4-COMMIT-20261201', 'QS-M4-COMMIT-ROOT   ', boot] if a.root_commit else ['QS-M4-CONFIG-20261201', 'QS-M4-CONFIG-ROOT   ', boot] if a.config_protection else ['QS-M4-RESET-20261201', 'QS-M4-RESET-ROOT    ', boot])
        assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /overlay/upper/etc/quickstart/storage/root-maintenance.json && echo absent').strip() == 'absent'

    fence()
    paths = ['/usr', '/usr/libexec', '/www', '/www/luci-static', '/www/luci-static/quickstart', '/usr/lib/lua/luci/view', '/usr/lib/lua/luci/view/quickstart']
    quoted = ' '.join(shlex.quote(path) for path in paths)
    before = m.remote('stat -c %u:%a:%F ' + quoted).splitlines()
    assert len(before) == len(paths) and all(line in ['0:755:directory', '0:2755:directory', '0:775:directory', '0:2775:directory'] for line in before)
    configs = m.remote('sha256sum /etc/config/fstab /etc/config/dockerd')
    fence()
    changed = [path for path, state in zip(paths, before) if state in ['0:775:directory', '0:2775:directory']]
    if changed:
        m.remote('chmod g-w ' + ' '.join(shlex.quote(path) for path in changed))
    after = m.remote('stat -c %u:%a:%F ' + quoted).splitlines()
    assert len(after) == len(paths) and all(line in ['0:755:directory', '0:2755:directory'] for line in after)
    assert m.remote('sha256sum /etc/config/fstab /etc/config/dockerd') == configs
    fence()
    r = {'status': 'passed-owned-blank-vm-deploy-trust-precheck', 'bootId': boot, 'dmi': 'QS-M4-COMMIT-20261201' if a.root_commit else 'QS-M4-CONFIG-20261201' if a.config_protection else 'QS-M4-RESET-20261201', 'paths': paths, 'before': before, 'after': after, 'configurationHashes': configs, 'storageApplyCount': 0, 'sandboxPresent': False, 'scope': 'fixed root-owned installation parents in new blank disposable VM only; no automatic production permission repair'}
    a.out.write_text(json.dumps(r, indent=2) + '\n')
    print(json.dumps({'status': r['status'], 'changedPaths': sum(x != y for x, y in zip(before, after)), 'storageApplyCount': 0}))


if __name__ == '__main__':
    main()
