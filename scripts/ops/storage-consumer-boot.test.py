#!/usr/bin/env python3
"""Drive real boot CLI fences with a private transport; no VM or API calls."""
import json
import copy
import importlib.util
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
DMI = 'QS-M5-CONSUMER-20261203'
OLD = '11111111-1111-4111-8111-111111111111'
NEW = '22222222-2222-4222-8222-222222222222'
TASKS = ['a' * 64, 'b' * 64, 'c' * 64]
SPEC = importlib.util.spec_from_file_location('consumer_boot', ROOT / 'scripts/ops/storage-consumer-boot.py')
BOOT = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BOOT)


class NativeDockerMountTests(unittest.TestCase):
    def setUp(self):
        evidence = ROOT / 'docs/product/storage-production-20261130/M5/consumer-continuity/p3-boot-observe-r1/inventory-diagnosis.json'
        self.fs = next(x for x in json.loads(evidence.read_text())['resources']
                       if x['kind'] == 'filesystem' and x['parents'][0].startswith('lv:'))
        self.mount, self.docker = self.fs['mounts']

    def test_actual_native_boot_shared_bind_is_accepted(self):
        BOOT.verify_mounts(self.fs, self.mount, self.docker)

    def test_shared_bind_does_not_exempt_other_or_unmounted_volumes(self):
        for mount in [self.mount, None]:
            with self.subTest(mount=mount), self.assertRaises(AssertionError):
                BOOT.verify_mounts(self.fs, mount)

    def test_foreign_device_root_unshared_or_extra_mount_is_rejected(self):
        for old, new in [('36 31 253:4', '36 31 253:9'),
                         (' /docker ', ' /other '), (' shared:1', ''),
                         (' - ext4 ', ' - xfs ')]:
            with self.subTest(change=new), self.assertRaises(AssertionError):
                fs = copy.deepcopy(self.fs)
                fs['details']['mountRecords'] = fs['details']['mountRecords'].replace(old, new)
                BOOT.verify_mounts(fs, self.mount, self.docker)
        for field in ['mounts', 'mountRecords']:
            with self.subTest(field=field), self.assertRaises(AssertionError):
                fs = copy.deepcopy(self.fs)
                if field == 'mounts':
                    fs['mounts'].append('/mnt/unknown')
                else:
                    fs['details'][field] += '\n' + fs['details'][field].splitlines()[0]
                BOOT.verify_mounts(fs, self.mount, self.docker)


class GenericInitializationTests(unittest.TestCase):
    def setUp(self):
        evidence = ROOT / 'docs/product/storage-production-20261130/M5/consumer-continuity/p3-boot-observe-r2/inventory-diagnosis.json'
        self.rows = json.loads(evidence.read_text())['volumes']
        self.raw = next(row for row in self.rows if row['registered']['initialization'] == 'raw')
        self.raw['lv'] = json.loads((evidence.parent / 'raw-lv-readonly.json').read_text())

    def test_actual_ready_raw_registration_has_no_filesystem(self):
        BOOT.verify_generic_filesystems(self.raw['registered'], self.raw['lv'], self.raw['filesystems'])

    def test_formatted_volume_missing_filesystem_is_rejected(self):
        row = next(row for row in self.rows if row['registered']['initialization'] != 'raw')
        with self.assertRaises(AssertionError):
            BOOT.verify_generic_filesystems(row['registered'], row['lv'], [])

    def test_raw_with_filesystem_or_mount_is_rejected(self):
        formatted = next(row for row in self.rows if row['filesystems'])
        for filesystems in [formatted['filesystems'], []]:
            with self.subTest(filesystems=bool(filesystems)), self.assertRaises(AssertionError):
                lv = copy.deepcopy(self.raw['lv'])
                lv['mounts'] = ['/mnt/unexpected']
                BOOT.verify_generic_filesystems(self.raw['registered'], lv, filesystems)


class ConsumerBootFenceTests(unittest.TestCase):
    def run_cli(self, phase='observe', unavailable=False, root_present=False, expected_boot=None):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            trace, helper = root / 'trace', root / 'helper.py'
            helper.write_text(f'''from pathlib import Path
import json
SSH=['ssh','-p','27672']
URL='http://127.0.0.1:27680/'
calls=0
def remote(command):
 global calls
 with Path({str(trace)!r}).open('a') as stream:stream.write(json.dumps(command)+'\\n')
 calls+=1
 if {unavailable!r} and calls==1:raise RuntimeError('SSH not ready')
 if command.startswith('cat /sys/class/dmi/id/product_serial'):return {DMI!r}+'\\n'+{(OLD if phase == 'request' else NEW)!r}
 if command.startswith('cat /sys/class/block/nvme0n1'):
  return 'QS-M5-CONSUMER-BATCH\\n'+{'QS-M5-CONSUMER-UI' if root_present else 'foreign-disk'!r}
 if command.startswith('test ! -e /etc/quickstart/sandbox/root.json'):return 'present'
 raise AssertionError('unexpected command')
def create(boot):raise AssertionError('API authentication before a complete fence')
''')
            started = {'dmi': DMI, 'sshPort': 27672, 'webPort': 27680,
                       'batchSerial': 'QS-M5-CONSUMER-BATCH', 'uiSerial': 'QS-M5-CONSUMER-UI'}
            deployment = {'dmi': DMI, 'status': 'passed-new-consumer-SDK-package-install-only', 'bootId': OLD}
            fixture = {'status': 'passed-new-consumer-fixture-ready-not-migration-acceptance',
                       'continuousContainer': True, 'containerID': 'd' * 64, 'tasks': [{'id': task} for task in TASKS[:2]],
                       'copiedHistoricalRegistrationArchive': '/etc/quickstart/storage/lab/docker.before.json'}
            migration = {'status': 'passed', 'tasks': [{'id': TASKS[2], 'state': 'succeeded'}], 'after': {'containerID': 'd' * 64}}
            generic = {'status': 'passed', 'tasks': []}
            prior = {'phase': 'request', 'rebootRequests': 1, 'bootBefore': OLD, 'taskIDs': TASKS,
                     'status': 'one-boot-request-acceptance-unknown-never-repeat'}
            command = ['python3', str(ROOT / 'scripts/ops/storage-consumer-boot.py'), '--phase', phase,
                       '--private-helper', str(helper), '--out', str(root / 'out')]
            if expected_boot:
                command.extend(['--expected-boot-id', expected_boot])
            for name, value in [('started', started), ('deployment', deployment), ('fixture', fixture),
                                ('migration', migration), ('generic', generic), ('prior', prior)]:
                file = root / (name + '.json')
                file.write_text(json.dumps(value))
                if name != 'prior' or phase == 'observe':
                    command.extend(['--' + name, str(file)])
            result = subprocess.run(command, capture_output=True, text=True, timeout=15)
            report = json.loads((root / 'out/review.json').read_text())
            commands = [json.loads(line) for line in trace.read_text().splitlines()]
            return result, report, commands

    def test_observer_waits_for_ssh_then_rejects_foreign_disk_before_auth(self):
        result, report, commands = self.run_cli(unavailable=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(report['sshUnavailableSamples'], 1)
        self.assertEqual(report['bootAfter'], NEW)
        self.assertEqual(report['rebootRequests'], 0)
        self.assertEqual(report['storageApplyCount'], 0)
        self.assertEqual(len(commands), 4)
        self.assertNotIn('API authentication', result.stderr)

    def test_request_rejects_existing_logical_root_before_any_reboot(self):
        result, report, commands = self.run_cli(phase='request', root_present=True)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(report['rebootRequests'], 0)
        self.assertTrue(commands[-1].startswith('test ! -e /etc/quickstart/sandbox/root.json'))
        self.assertFalse(any(command == 'sync\nreboot' for command in commands))

    def test_readonly_continuation_rejects_another_boot_before_auth(self):
        result, report, commands = self.run_cli(expected_boot='33333333-3333-4333-8333-333333333333')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(len(commands), 1)
        self.assertIn('continuation boot changed', result.stderr)
        self.assertEqual(report['rebootRequests'], 0)


if __name__ == '__main__':
    unittest.main()
