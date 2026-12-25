#!/usr/bin/env python3
"""Defer first native Docker start only in the new unbooted manual R3 tree.

This is fixture preparation, not a product migration or a cleanup feature.
The native owner initializes Docker on a newly created independent filesystem.
"""
import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--manual-payload', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    spec = importlib.util.spec_from_file_location('manual', Path(__file__).with_name('manual-storage-image.py'))
    m = importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    root, marker = m.manual_scope(3)
    assert a.manual_payload.resolve() == root / 'manual-payload.json'
    assert (root / '.qs-manual-image-owned').read_text() == marker
    assert not any(root.glob('b[123]')), 'fixture setup must precede every compose and boot'
    raw = a.manual_payload.read_bytes();proof = json.loads(raw)
    assert proof['round'] == 3 and proof['deploymentKind'] == 'manual-payload' and proof['SDKQualified'] is False
    assert not proof.get('initialDockerStartDeferred')
    tree = root / 'tree';m.validate_payload(proof, tree);m.validate_initial_docker(proof, tree)
    source = tree / 'opt/docker'
    assert not source.is_symlink() and (not source.exists() or not any(source.iterdir()))
    a.out.mkdir(exist_ok=False)
    with (root / 'manual-payload-before-first-docker.json').open('xb') as f:
        f.write(raw);f.flush();os.fsync(f.fileno())
    (tree / 'etc/rc.d/S99dockerd').unlink()
    proof.update(initialDockerStartDeferred=True, initialDockerStartupTarget='../init.d/dockerd',
                 initialDockerFixture='first configuration on a new independent generic EXT4; no embedded Docker data ever initialized',
                 beforeFirstDockerProofSHA256=hashlib.sha256(raw).hexdigest())
    m.validate_initial_docker(proof, tree)
    text = json.dumps(proof, indent=2) + '\n'
    next_file = root / 'manual-payload.next.json'
    with next_file.open('x') as f:
        f.write(text);f.flush();os.fsync(f.fileno())
    os.replace(next_file, a.manual_payload)
    (a.out / 'review.json').write_text(text)
    print('new manual R3 first-Docker fixture staged; no VM started or existing directory moved')


if __name__ == '__main__':main()
