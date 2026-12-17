#!/usr/bin/env python3
"""Fixed COW signed root create/inspect; dropped response only queries original key."""
import argparse
import importlib.util
import json
from pathlib import Path
import time
import urllib.request


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--private-helper', required=True)
    p.add_argument('--out', type=Path, required=True)
    args = p.parse_args()
    args.out.mkdir(parents=True, exist_ok=False)
    spec = importlib.util.spec_from_file_location('private', args.private_helper)
    helper = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(helper)
    report = {'status': 'running', 'checks': [], 'tasks': [], 'rootCreateApplyPosts': 0}
    journal_path = '/overlay/upper/etc/quickstart/storage/root-points.json'
    create_key = 'm4f-root-signed-create-20261201-r1'
    inspect_key = 'm4f-root-signed-inspect-20261201-r1'

    def save():
        (args.out / 'review.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def check(name, good):
        assert good, name
        report['checks'].append(name)
        save()

    def proof():
        return helper.remote('cat /proc/sys/kernel/random/boot_id; sha256sum /overlay/upper/etc/quickstart/sandbox/root.json /overlay/upper/etc/quickstart/storage/tasks/880d2524f9146038c9ce1c10ad78cb0384ddfe16dcd3e1bba2ce7a42a55b73be.json /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel; stat -c %a:%u:%g /root/qs-m4e-resume-preserved /mnt/m4f-points-data/m4c-sentinel').strip()

    def preview(draft):
        # A refused read-only preflight is safe to repeat while the display
        # observer releases its lease; this never repeats an accepted apply.
        until = time.monotonic() + 60
        while True:
            try:
                return helper.api('sandbox/points/plans/', draft)
            except RuntimeError as exc:
                if 'STORAGE_BUSY' not in str(exc) or time.monotonic() >= until:
                    raise
                time.sleep(2)

    def wait(task):
        report['tasks'].append({'id': task['id'], 'state': task['state']})
        save()
        until = time.monotonic() + 240
        while task['state'] in ('queued', 'running') and time.monotonic() < until:
            time.sleep(3)
            task = helper.api('task/?id=' + task['id'])
        # Never save an executable plan signature or authentication material.
        report['tasks'][-1] = {k: task[k] for k in ('id', 'state', 'steps', 'response', 'error') if k in task}
        save()
        check('original signed task completed ' + task['id'][:8], task['state'] == 'succeeded')
        return task

    try:
        check('fixed owned root point guest and boot', helper.remote('cat /sys/class/dmi/id/product_serial').strip() == 'QS-M4-POINTS-20261130' and helper.remote('cat /proc/sys/kernel/random/boot_id').strip() == 'c314b144-f2e3-4fcf-ac96-df266564d191')
        helper.create('c314b144-f2e3-4fcf-ac96-df266564d191')
        report['proofBefore'] = proof()
        before = json.loads(helper.remote('cat ' + journal_path))
        report['journalBefore'] = before
        check('five retained points before signed gate', len(before['records']) == 5)
        root = json.loads(helper.remote('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
        source_id = root['volume']['id']
        # Any earlier unknown acceptance must be inspected, never resubmitted.
        check('create key has never been accepted', helper.api('task-by-key/?key=' + create_key)['state'] == 'not-found')
        ready = preview({'owner': 'system', 'sourceId': source_id, 'action': 'create'})
        params = ready['plan']['request']['parameters']
        if isinstance(params, str):
            params = json.loads(params)
        report['signedBinding'] = {k: params[k] for k in ('rootTaskId', 'rootBootId', 'draft')}
        check('signed default name and original root/boot binding', params['draft']['name'] == '系统改动恢复点' and params['rootTaskId'] == root['taskId'] and params['rootBootId'] == root['observedBootId'] and ready['source']['kind'] == 'root_overlay')
        check('preflight did not create a point', json.loads(helper.remote('cat ' + journal_path)) == before)
        payload = {'plan': ready['plan'], 'idempotencyKey': create_key, 'confirmation': ready['confirmation'], 'acknowledged': True}
        report['createKey'] = create_key
        report['rootCreateApplyPosts'] = 1
        save()
        session = json.loads(Path('/tmp/qs-storage-m4f-private-session.json').read_text())
        req = urllib.request.Request('http://127.0.0.1:24080/cgi-bin/luci/istore/storage/v1/sandbox/points/apply/', data=json.dumps(payload, ensure_ascii=False).encode(), headers={'Cookie': 'sysauth_http=' + session['sid'], 'Content-Type': 'application/json'})
        # Deliberately discard the response body. The client has no task ID and
        # must resolve this same key rather than send another creation request.
        with urllib.request.urlopen(req, timeout=180):
            pass
        report['applyResponseBodyDiscarded'] = True
        save()
        found = helper.api('task-by-key/?key=' + create_key)
        report['acceptanceLookup'] = {'state': found['state'], 'taskId': found.get('task', {}).get('id')}
        save()
        check('unknown acceptance finds original signed task by key', found['state'] == 'found' and found['task']['plan']['request']['action'] == 'recovery-create')
        task = wait(found['task'])
        duplicate = helper.api('sandbox/points/apply/', payload)
        report['rootCreateApplyPosts'] += 1
        check('explicit idempotency replay returns original completed task', duplicate['id'] == task['id'])
        after = json.loads(helper.remote('cat ' + journal_path))
        report['journalAfterCreate'] = after
        records = after['records']
        check('one new point and all earlier evidence retained', len(records) == 6 and records[:5] == before['records'])
        created = records[-1]
        check('point belongs to original signed task and known filesystem consistency', created['taskKey'] == 'qs-point-' + task['id'] and created['point']['name'] == '系统改动恢复点' and created['point']['state'] == 'available' and created['point']['consistency'] == 'filesystem' and created['freezeState'] == 'released' and bool(created['snapshotUuid']) and created['root']['taskId'] == root['taskId'])
        original = next(r for r in records if r['point']['state'] == 'unverified')
        review = preview({'owner': 'system', 'sourceId': source_id, 'action': 'inspect', 'pointId': original['point']['id']})
        check('inspect key has never been accepted', helper.api('task-by-key/?key=' + inspect_key)['state'] == 'not-found')
        inspected = wait(helper.api('sandbox/points/apply/', {'plan': review['plan'], 'idempotencyKey': inspect_key, 'confirmation': review['confirmation'], 'acknowledged': True}))
        final = json.loads(helper.remote('cat ' + journal_path))
        report['journalAfterInspect'] = final
        check('inspection does not recreate or promote unknown consistency', final == after and next(r for r in final['records'] if r['point']['id'] == original['point']['id'])['point']['consistency'] == 'unknown')
        for action in ('restore', 'delete', 'clone'):
            try:
                preview({'owner': 'system', 'sourceId': source_id, 'action': action, 'pointId': created['point']['id'], 'name': 'closed'})
            except RuntimeError as exc:
                check('unsupported root action stays closed ' + action, 'ROOT_RECOVERY_ACTION_UNVERIFIED' in str(exc))
            else:
                raise AssertionError('unsupported root action admitted')
        try:
            helper.api('recovery/plans/', {'owner': 'system', 'sourceId': source_id, 'action': 'create', 'name': 'generic must refuse root'})
        except RuntimeError:
            check('generic recovery cannot adopt managed root', True)
        else:
            raise AssertionError('generic owner adopted root')
        report['proofAfter'] = proof()
        check('original root task, boot, files and modes retained without reformat', report['proofAfter'] == report['proofBefore'] and created['volume']['fsUUID'] == '6ae799ce-0133-4061-8f20-a7b9433762e4')
        check('A primary action remains closed until UI integration', bool(helper.api('sandbox/')['pointReason']))
        report['status'] = 'passed'
    except BaseException as exc:
        report['status'], report['error'] = 'failed', str(exc)
        raise
    finally:
        save()
    print(json.dumps({'status': report['status'], 'checks': len(report['checks']), 'tasks': len(report['tasks'])}))


if __name__ == '__main__':
    main()
