#!/usr/bin/env python3
"""Embed the partial-reset fixture only in a new owned offline test tree."""
import argparse
import hashlib
import json
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--root', type=Path, required=True)
    a = p.parse_args()
    root = a.root.resolve(strict=True)
    work = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
    assert root.name == 'tree' and root.parent.parent == work and root.parent.name.startswith('m4-rf-fw-r')
    assert (root.parent / '.qs-firmware-owned').read_text().strip() == 'quickstart-root-reset-partial-v4-20261202'
    assert (root / '.qs-firmware-owned').is_file()
    target = root / 'usr/sbin/mount_root'
    manifest = root / 'usr/share/quickstart/root-sandbox.json'
    doc = json.loads(manifest.read_text())
    assert doc['version'] == 4 and hashlib.sha256(target.read_bytes()).hexdigest() == doc['files']['/usr/sbin/mount_root']
    raw = target.read_text()
    anchor, call = 'mount_extroot()\n{\n', '\t/usr/libexec/quickstart-storage-guard root-sandbox-prepare\n'
    assert raw.count(anchor) == 1 and raw.count(call) == 1
    fixture = Path('scripts/firmware/fixtures/root-reset-interrupt.sh').read_text()
    raw = raw.replace(anchor, fixture + '\n' + anchor, 1).replace(call, '\tqs_interrupt_reset_fixture\n', 1)
    target.write_text(raw)
    target.chmod(0o755)
    doc['files']['/usr/sbin/mount_root'] = hashlib.sha256(target.read_bytes()).hexdigest()
    manifest.chmod(0o600)
    manifest.write_text(json.dumps(doc, sort_keys=True, separators=(',', ':')))
    manifest.chmod(0o444)
    print('test-only reset interruption wrapper embedded; immutable manifest updated')


if __name__ == '__main__':
    main()
