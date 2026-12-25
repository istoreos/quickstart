#!/usr/bin/env python3
"""Read-only fixed-COW root point cache/latency gate, no root POST or replay."""
import argparse
import importlib.util
import json
from pathlib import Path
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'reads': [], 'storagePostCount': 0}

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/root-points.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    def read():
        start = time.monotonic()
        value = helper.api('sandbox/points/')
        seconds = time.monotonic() - start
        report['reads'].append({'seconds': seconds, 'readState': value['readState'], 'sampledAt': value.get('sampledAt'), 'ids': [p['id'] for p in value['points']]})
        save()
        assert seconds < 2, 'display GET blocked on native root observation'
        return value

    try:
        check('exact owned points guest and boot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'c314b144-f2e3-4fcf-ac96-df266564d191')
        helper.create('c314b144-f2e3-4fcf-ac96-df266564d191')
        report['proofBefore'] = proof()
        journal = json.loads(helper.remote('cat /overlay/upper/etc/quickstart/storage/root-points.json'))
        expected = {r['point']['id'] for r in journal['records']}
        check('five actual registered points before read', len(expected) == 5)
        deadline = time.monotonic() + 100
        current = read()
        report['first'] = current
        while current['readState'] != 'fresh' and time.monotonic() < deadline:
            time.sleep(3)
            current = read()
        report['fresh'] = current
        check('background publishes complete current root point observation', current['readState'] == 'fresh' and {p['id'] for p in current['points']} == expected)
        check('known consistency and unknown consistency stay distinct', sum(p['state'] == 'available' and p['consistency'] == 'filesystem' for p in current['points']) == 4 and sum(p['state'] == 'unverified' and p['consistency'] == 'unknown' for p in current['points']) == 1)
        check('unverified restore and delete actions stay closed', len(current['sources']) == 1 and current['sources'][0]['kind'] == 'root_overlay' and bool(current['sources'][0]['blockedActions']['restore']) and bool(current['sources'][0]['blockedActions']['delete']))
        for _ in range(8):
            next_value = read()
            check('poll retains rows and same sampled observation ' + str(_ + 1), next_value['points'] == current['points'] and next_value['sampledAt'] == current['sampledAt'])
        check('root status reads complete without waiting for base hashing', max(r['seconds'] for r in report['reads']) < 2)
        report['proofAfter'] = proof()
        check('read observation leaves root, points, file hashes and attributes unchanged', report['proofAfter'] == report['proofBefore'])
        check('public sandbox primary action still closed pending signed write gate', bool(helper.api('sandbox/')['pointReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'reads': len(report['reads'])}))


if __name__ == '__main__':
    main()
