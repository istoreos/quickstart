#!/usr/bin/env python3
"""One owned-loop timing probe; never accepts an existing block device."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
import subprocess


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--mode', choices=['control', 'control2', 'held', 'fixed', 'fixed2'], required=True)
    p.add_argument('--expected-sha256')
    p.add_argument('--binary', type=Path, required=True)
    p.add_argument('--private-helper', type=Path, required=True)
    p.add_argument('--deployment', type=Path, required=True)
    p.add_argument('--completed', type=Path, required=True)
    p.add_argument('--out', type=Path, required=True)
    a = p.parse_args()
    d, previous = [json.loads(v.read_text()) for v in [a.deployment, a.completed]]
    assert d['status'] == 'passed-owned-gpt-cold-boot-and-paired-deployment' and d['sshPort'] == 26672
    assert previous['status'] == 'diagnostic-completed' and previous['commands'] == 64 and previous['terminal'][0]['state'] == 'succeeded'
    spec = importlib.util.spec_from_file_location('private', a.private_helper)
    m = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(m)
    assert m.SSH[m.SSH.index('-p')+1] == '26672'
    assert m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == ['QS-M5-GPT-20261202',d['bootId']]
    assert m.remote('pidof quickstart || true').strip() == ''
    assert m.remote('test ! -e /overlay/upper/etc/quickstart/sandbox/root.json && test ! -e /etc/quickstart/storage/test-disks/m5-delete-open-'+a.mode+'-extra2.img && echo ready').strip() == 'ready'
    a.out.mkdir(exist_ok=False)
    digest = hashlib.sha256(a.binary.read_bytes()).hexdigest()
    if a.mode.startswith('fixed'):
        assert a.expected_sha256 and digest == a.expected_sha256, 'require completed immutable build proof'
    elif a.expected_sha256:
        assert digest == a.expected_sha256
    r = {'status':'one-shot-native-loop-probe-starting','mode':a.mode,'binarySHA256':digest,'bootId':d['bootId'],'nativeBatchLayoutApplyCount':0,'rebootCount':0}
    def save(): (a.out/'review.json').write_text(json.dumps(r,indent=2)+'\n')
    save()
    scp=['scp','-O',*m.SSH[1:]]; scp[scp.index('-p')]='-P'; scp.pop()
    remote='/tmp/qs-m5-delete-open-lab'
    subprocess.run([*scp,str(a.binary),'root@127.0.0.1:'+remote],capture_output=True,check=True)
    assert m.remote('chmod 700 '+remote+'\nsha256sum '+remote).split()[0]==digest
    with (a.out/'trace.jsonl').open('x') as output, (a.out/'stderr.txt').open('x') as error:
        run=subprocess.run(m.SSH+[remote+' delete-open-'+a.mode],stdout=output,stderr=error,timeout=150)
    events=[json.loads(line) for line in (a.out/'trace.jsonl').read_text().splitlines()]
    r.update(status='native-loop-probe-completed' if run.returncode==0 else 'native-loop-probe-red-preserve-fixture-and-task',exitCode=run.returncode,events=len(events),terminal=[v for v in events if v['event']=='terminal'],commands=[v for v in events if v['event']=='command'],nodeAfterCommand=[v for v in events if v['event']=='node-after-command'])
    save()
    print(json.dumps({k:r[k] for k in ['status','mode','exitCode','events']}))
    raise SystemExit(run.returncode)


if __name__=='__main__': main()
