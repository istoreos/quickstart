#!/usr/bin/env python3
"""Embed a bounded interruption wrapper only in a new owned v5 test tree."""
import argparse
import hashlib
import json
from pathlib import Path

FIXTURE = Path('scripts/firmware/fixtures/root-commit-interrupt.sh')


def patch(raw):
    anchor = 'mount_extroot()\n{\n'
    call = '\t/usr/libexec/quickstart-storage-guard root-sandbox-prepare\n'
    if raw.count(anchor) != 1 or raw.count(call) != 1 or 'qs_interrupt_commit_fixture' in raw:
        raise ValueError('exact reviewed unwrapped v5 seam required')
    return raw.replace(anchor, FIXTURE.read_text() + '\n' + anchor, 1).replace(call, '\tqs_interrupt_commit_fixture\n', 1)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--root', type=Path, required=True)
    args = parser.parse_args()
    root = args.root.resolve(strict=True)
    work = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work')
    assert root.name == 'tree' and root.parent.parent == work and root.parent.name.startswith('m4-commit-fault-fw-r')
    assert (root.parent / '.qs-firmware-owned').read_text() == 'quickstart-root-commit-v5-20261202\n'
    assert (root / '.qs-firmware-owned').is_file()
    target, manifest = root / 'usr/sbin/mount_root', root / 'usr/share/quickstart/root-sandbox.json'
    doc = json.loads(manifest.read_text())
    assert doc['version'] == 5 and hashlib.sha256(target.read_bytes()).hexdigest() == doc['files']['/usr/sbin/mount_root']
    target.write_text(patch(target.read_text()))
    target.chmod(0o755)
    doc['files']['/usr/sbin/mount_root'] = hashlib.sha256(target.read_bytes()).hexdigest()
    manifest.chmod(0o600)
    manifest.write_text(json.dumps(doc, sort_keys=True, separators=(',', ':')))
    manifest.chmod(0o444)
    print('test-only commit interruption wrapper embedded; production guard unchanged')


if __name__ == '__main__':
    main()
