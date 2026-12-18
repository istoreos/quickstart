#!/usr/bin/env python3
"""Continue the exact deletion fault task after a known busy acknowledgement."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import time


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--prior-report', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    prior = json.loads(args.prior_report.read_text())
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'deleteApplyPosts': 0, 'createApplyPosts': 0, 'acknowledgementBusyCount': 0}
    journal_path = '/overlay/upper/etc/quickstart/storage/root-points.json'
    key = 'm4f-root-delete-loss-20261201-r1'
    task_id = hashlib.sha256(json.dumps(key).encode()).hexdigest()

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def busy_only(path, data):
        until = time.monotonic() + 120
        while True:
            try:
                return helper.api(path, data)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                report['acknowledgementBusyCount'] += 1
                save()
                time.sleep(2)

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/tasks/880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    try:
        check('prior round captured exact kill and unknown deletion before busy acknowledgement', prior['status'] == 'failed' and prior['mode'] == 'loss' and prior['deleteApplyPosts'] == 1 and prior['error'].startswith('STORAGE_BUSY:') and prior['monitor']['backendKilled'] and prior['monitor']['guardSurvivedBackend'] and prior['monitor']['taskId'] == task_id and 'orphan deletion is unknown without changing original point consistency' in prior['checks'])
        check('same fixed guest and boot; no new target', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'bc9395fd-18f2-4b83-8a4b-f853efda90ea')
        helper.create('bc9395fd-18f2-4b83-8a4b-f853efda90ea')
        check('original root control and all preserved files unchanged', proof() == prior['proofBefore'])
        before = json.loads(helper.remote('cat ' + journal_path))
        report['journalBefore'] = before
        check('same orphan registration retained without retry', before == prior['journalAfterRestart'])
        record = before['records'][-1]
        check('only dedicated deletion identity selected', record['point']['id'] == prior['monitor']['pointId'] and record['deletion']['taskId'] == task_id and record['deletion']['state'] == 'unknown' and record['taskKey'] == 'qs-point-' + prior['tasks'][0]['id'])
        original = helper.api('task-by-key/?key=' + key)
        check('original interrupted task found by same key', original['state'] == 'found' and original['task']['id'] == task_id and original['task']['state'] == 'interrupted')
        ack = busy_only('task/reconcile/', {'id': task_id, 'acknowledge': True})
        check('explicit same-task acknowledgement completed; no deletion replay', ack['id'] == task_id and ack['state'] == 'failed')
        check('acknowledgement did not rewrite point outcome', json.loads(helper.remote('cat ' + journal_path)) == before)
        inspect_key = 'm4f-root-delete-loss-inspect-20261201-r1'
        check('new inspection key unused', helper.api('task-by-key/?key=' + inspect_key)['state'] == 'not-found')
        ready = busy_only('sandbox/points/plans/', {'owner': 'system', 'sourceId': record['volume']['id'], 'action': 'inspect', 'pointId': record['point']['id']})
        task = helper.api('sandbox/points/apply/', {'plan': ready['plan'], 'idempotencyKey': inspect_key, 'confirmation': ready['confirmation'], 'acknowledged': True})
        until = time.monotonic() + 240
        while task['state'] in ('queued', 'running') and time.monotonic() < until:
            time.sleep(3)
            task = helper.api('task/?id=' + task['id'])
        report['inspectTask'] = {k: task[k] for k in ('id', 'state', 'steps', 'response', 'error') if k in task}
        check('new observation-only inspect completed', task['state'] == 'succeeded')
        after = json.loads(helper.remote('cat ' + journal_path))
        report['journalAfter'] = after
        deleted = after['records'][-1]
        check('exact absent snapshot recorded deleted without another delete request', len(after['records']) == len(before['records']) and after['records'][:-1] == before['records'][:-1] and deleted['point']['state'] == 'deleted' and deleted['deletion']['state'] == 'done' and deleted['snapshotUuid'] == record['snapshotUuid'] and deleted['taskKey'] == record['taskKey'] and deleted['point']['consistency'] == 'filesystem')
        inventory = helper.api('inventory/?refresh=1')
        check('actual dedicated snapshot gone while original root LV remains', not any(r.get('identity', {}).get('uuid') == record['snapshotUuid'] for r in inventory['resources']) and any(r.get('identity', {}).get('uuid') == record['volume']['uuid'] for r in inventory['resources']))
        check('original root, file hashes, modes and enable task still retained', proof() == prior['proofBefore'])
        original = helper.api('task-by-key/?key=' + key)
        check('interrupted history remains failed rather than inferred success', original['task']['id'] == task_id and original['task']['state'] == 'failed')
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'deleteApplyPosts': report['deleteApplyPosts']}))


if __name__ == '__main__':
    main()
