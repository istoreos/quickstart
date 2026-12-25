"""Exercise the real observer CLI; fake transport rejects every storage write."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
GATE = ROOT / 'docs/product/storage-production-20261130/M5/mbr-rebuild/gate-c'
BOOT = json.loads((GATE / 'preservation-after-stop-r3.json').read_text())['observedBootId']
HELPER = '''
import json,re
from pathlib import Path
c=CONFIG
SSH=['ssh','-p',str(c['deployment']['sshPort'])]
calls=[]; fenced=set()
def record(kind,value):
 calls.append([kind,value]);Path(c['calls']).write_text(json.dumps(calls))
def remote(command):
 record('remote',command)
 if c['mode']=='late' and len(calls)==1:raise RuntimeError('private VM command failed: 255')
 if command=='cat /proc/sys/kernel/random/boot_id':return '22222222-2222-4222-8222-222222222222' if c['mode']=='wrong-boot' else c['boot']
 if command=='cat /sys/class/dmi/id/product_serial':
  fenced.add('identity');return 'OTHER-VM' if c['mode']=='wrong-identity' else 'QS-M5-GPT-20261202'
 if 'test ! -e /overlay/upper/etc/quickstart/sandbox/root.json' in command:
  fenced.add('association');return 'absent'
 if command.startswith('sha256sum /etc/config/fstab '):return c['previous']['configurationProof']
 if command.startswith('sha256sum /overlay/upper/etc/quickstart/storage/tasks/'):
  ids=re.findall('/tasks/([a-f0-9]{64})[.]json',command)
  if ids==[v['id'] for v in c['previous']['originalTasks']]:return c['previous']['originalHistory']
  assert ids==[v['id'] for v in c['previous']['cycleTasks']];return c['previous']['cycleHistory']
 if command=='sha256sum '+c['previous']['target']+'/mbr-new-retained':return c['previous']['fileSHA256']+'  file'
 if command.startswith('stat -c %i:%h:%a:%u:%g '+c['previous']['target']+'/mbr-new-'):
  return c['previous']['fileStat']
 raise AssertionError('unexpected or mutating command: '+command)
def create(boot):
 record('create',boot)
 assert boot==c['boot'] and fenced=={'identity','association'}
def api(endpoint,body=None):
 assert body is None,'observer attempted a storage POST'
 assert fenced=={'identity','association'}
 record('GET',endpoint)
 if endpoint=='inventory/?refresh=1':return {'resources':c['resources']}
 assert endpoint.startswith('task/?id=')
 task=endpoint.split('=',1)[1];assert task in {v['id'] for v in c['previous']['originalTasks']+c['previous']['cycleTasks']}
 return {'id':task,'state':'succeeded'}
'''


class ObserverTests(unittest.TestCase):
    def run_case(self, mode):
        with tempfile.TemporaryDirectory(prefix='qs-mbr-observer-') as directory:
            root = Path(directory)
            deployment = json.loads((GATE / 'deploy-r3/review.json').read_text())
            previous = json.loads((GATE / 'boot-request-r3/review.json').read_text())
            resources = [{**deployment[key + 'Disk'], 'partitionTable': 'gpt'} for key in ['batch', 'ui']]
            for fs in previous['filesystems']:
                resources += [
                    {'id': fs['partId'], 'identity': {'uuid': fs['partUUID']}, 'extent': fs['extent']},
                    {'id': fs['fsId'], 'filesystem': 'ext4', 'identity': {'uuid': fs['uuid']},
                     'mounts': [previous['target']] if fs['fsId'] == previous['chosen']['fsId'] else []},
                ]
            config = {'mode': mode, 'boot': BOOT, 'deployment': deployment, 'previous': previous,
                      'resources': resources, 'calls': str(root / 'calls.json')}
            helper = root / 'private.py'
            helper.write_text(HELPER.replace('CONFIG', repr(config), 1))
            result = subprocess.run([
                sys.executable, str(ROOT / 'scripts/ops/storage-mbr-mount-boot.py'), '--phase', 'observe-boot',
                '--private-helper', str(helper), '--deployment', str(GATE / 'deploy-r3/review.json'),
                '--batch', str(GATE / 'native-batch-r3/review.json'), '--ui', str(GATE / 'native-ui-r3/review.json'),
                '--previous', str(GATE / 'boot-request-r3/review.json'), '--expected-boot-id', BOOT,
                '--out', str(root / 'out')], capture_output=True, text=True, timeout=15)
            report = json.loads((root / 'out/review.json').read_text())
            calls = json.loads((root / 'calls.json').read_text())
            return result, report, calls

    def test_initial_transport_refusal_waits_before_identity_and_never_writes(self):
        result, report, calls = self.run_case('late')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(report['status'], 'passed-MBR-results-one-ordinary-boot-retention')
        self.assertEqual(report['bootId'], BOOT)
        self.assertEqual(report['rebootRequests'], 0)
        self.assertEqual(report['acceptances'], [])
        self.assertEqual(len(report['checks']), 4)
        self.assertEqual(calls[0], ['remote', 'cat /proc/sys/kernel/random/boot_id'])
        self.assertEqual(sum(v[0] == 'create' for v in calls), 1)

    def test_changed_identity_stops_before_authentication_and_inventory(self):
        result, report, calls = self.run_case('wrong-identity')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(report['checks'], [])
        self.assertTrue(all(kind == 'remote' for kind, _ in calls))

    def test_another_new_boot_cannot_replace_the_authorized_observed_boot(self):
        result, report, calls = self.run_case('wrong-boot')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(report['checks'], [])
        self.assertIn('OBSERVED_BOOT_CHANGED', report['error'])
        self.assertTrue(all(kind == 'remote' for kind, _ in calls))


if __name__ == '__main__':
    unittest.main()
