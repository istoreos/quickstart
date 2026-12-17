#!/usr/bin/env python3
"""Retain original file expectations and the observed deletion for reentry."""
import argparse
import importlib.util
import json
from pathlib import Path


def main():
    p = argparse.ArgumentParser()
    p.add_argument('--private-helper', required=True)
    p.add_argument('--data', type=Path, required=True)
    p.add_argument('--deletion', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    a.out.mkdir(exist_ok=False)
    data, result = json.loads(a.data.read_text()), json.loads(a.deletion.read_text())
    assert data['status'] == 'passed-maintenance-running-data-fixture'
    assert result['status'] == 'passed-real-stopped-point-delete-original-root-and-other-point-retained'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.remote('cat /sys/class/dmi/id/product_serial; cat /sys/class/block/nvme0n1/device/serial; cat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M4-MAINT-20261201', 'QS-M4-MAINT-ROOT    ', result['bootId']]
    assert json.loads(m.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json')) == result['pointRecords']
    root = data['root']
    proof = m.remote('sha256sum /overlay/upper/etc/quickstart/storage/root-points.json /overlay/upper/etc/quickstart/storage/system-volumes.json /overlay/upper/etc/quickstart/storage/tasks/' + root['taskId'] + '.json /etc/config/fstab /rom/usr/share/quickstart/root-sandbox.json /rom/usr/libexec/quickstart-storage-guard')
    assert proof.splitlines()[1:] == data['controlProof'].splitlines()[1:]
    data.update(status='passed-maintenance-stopped-delete-data-baseline', pointRecords=result['pointRecords'], controlProof=proof, nativeDeleteEvidence=str(a.deletion), originalFileProofEvidence=str(a.data), scope='Original root files and hard links are expectations from the earlier actual running proof; no stopped root mount/read. Actual reentry must verify them again.')
    (a.out / 'baseline.json').write_text(json.dumps(data, ensure_ascii=False, indent=2) + '\n')
    print(json.dumps({'status': data['status'], 'applyCount': 0, 'rootMounts': 0, 'newFileProof': False}))


if __name__ == '__main__':
    main()
