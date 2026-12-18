#!/usr/bin/env python3
"""Regression for actual NVMe enumeration changes across the owned cold boot."""
import importlib.util
from pathlib import Path
import unittest
from unittest.mock import patch
import subprocess
import json
import copy

from storage_native_readiness import await_new_boot, native_fixture, terminal_task_states

spec = importlib.util.spec_from_file_location('outcome', Path(__file__).with_name('storage-native-root-points-outcome.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class NativeIdentityTests(unittest.TestCase):
    def test_retained_failed_history_is_never_erased_or_treated_as_success(self):
        file = Path(__file__).resolve().parents[2] / 'docs/product/storage-production-20261130/M5/manual-20261205/r3/raid-ui-r2/original-task.json'
        failed = json.loads(file.read_text())
        v = dict(deploymentKind='manual-payload', round=3, fixtureRevision=3, expectedFailedTaskIDs=[failed['id']])
        tasks = [failed, {'id': 'success', 'state': 'succeeded'}]
        self.assertEqual(terminal_task_states(v, tasks)[failed['id']], 'failed')
        for changed in [dict(round=2), dict(deploymentKind='native-sdk'), dict(expectedFailedTaskIDs=['foreign'])]:
            with self.subTest(changed=changed), self.assertRaises(AssertionError):terminal_task_states({**v, **changed}, tasks)
        for state in ['queued', 'running', 'failed', 'awaiting-reboot']:
            with self.subTest(state=state), self.assertRaises(AssertionError):terminal_task_states(v, [failed, {'id':'unexpected', 'state':state}])
        other = copy.deepcopy(failed)
        other['steps'][0]['error'] = 'another-failure'
        with self.assertRaises(AssertionError):terminal_task_states(v, [other])
        with self.assertRaises(AssertionError):terminal_task_states(v, tasks[1:])

    def test_maintenance_fixture_has_its_own_budget_and_exact_disks_ports_marker(self):
        v = dict(dmi='QS-M5-ROOTMAINT-20261204', round=1,
                 authorization='original-task-E3-native-maintenance-three-rounds',
                 memoryMiB=1024, vCPUs=2, sshPort=28572, webPort=28580,
                 batchSerial='QS-M5-ROOTMAINT-BATC', uiSerial='QS-M5-ROOTMAINT-UI',
                 labPath='/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m5-rootmaint-r1-20261204')
        with patch('pathlib.Path.read_text', return_value='quickstart-rootmaint-acceptance-20261204\n'):
            self.assertEqual(str(native_fixture(v)), v['labPath'])
            for changed in [dict(round=4), dict(dmi='QS-M5-ROOTQUAL-20261203'), dict(sshPort=28472),
                            dict(batchSerial='QS-M5-ROOTQUAL-BATCH'), dict(memoryMiB=512),
                            dict(authorization='user-approved-E1-extra2-20261204')]:
                with self.subTest(changed=changed), self.assertRaises(AssertionError):
                    native_fixture({**v, **changed})
        with patch('pathlib.Path.read_text', return_value='other-owner\n'), self.assertRaises(AssertionError):
            native_fixture(v)

    def test_manual_fixture_is_distinct_and_cannot_claim_SDK_qualification(self):
        root = Path(__file__).resolve().parents[2] / 'bin/storage-manual-20261205/vm-r1'
        v = dict(deploymentKind='manual-payload', SDKQualified=False, dmi='QS-M5-MANUAL-20261205', round=1,
                 authorization='user-manual-functional-validation-20261205', memoryMiB=1024, vCPUs=2,
                 sshPort=29072, webPort=29080, batchSerial='QS-M5-MANUAL-BATCH', uiSerial='QS-M5-MANUAL-UI', labPath=str(root))
        with patch('pathlib.Path.read_text', return_value='quickstart-manual-acceptance-20261205\n'):
            self.assertEqual(native_fixture(v), root)
            for changed in [dict(SDKQualified=True), dict(round=4), dict(dmi='QS-M5-ROOTMAINT-20261204'),
                            dict(sshPort=28572), dict(labPath='/tmp/foreign'), dict(memoryMiB=512)]:
                with self.subTest(changed=changed), self.assertRaises(AssertionError):native_fixture({**v, **changed})
        with patch('pathlib.Path.read_text', return_value='quickstart-rootmaint-acceptance-20261204\n'), self.assertRaises(AssertionError):native_fixture(v)

    def test_original_pair_survives_observed_device_number_swap(self):
        expected = ['QS-M5-ROOTQUAL-BATCH', 'QS-M5-ROOTQUAL-UI']
        actual = 'QS-M5-ROOTQUAL-UI   \nQS-M5-ROOTQUAL-BATCH\n'
        self.assertTrue(module.original_disks(actual, expected))
        self.assertTrue(module.original_disks('\n'.join(expected), expected))

    def test_duplicate_missing_foreign_or_extra_disk_refuses(self):
        expected = ['QS-M5-ROOTQUAL-BATCH', 'QS-M5-ROOTQUAL-UI']
        for rows in [expected[:1], [expected[0]] * 2, [expected[0], 'other'], expected + ['other']]:
            with self.subTest(rows=rows):
                self.assertFalse(module.original_disks('\n'.join(rows), expected))


class NewBootReadinessTests(unittest.TestCase):
    def test_real_transport_timeout_and_ssh_error_keep_reading_same_operation(self):
        old, new = '11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222'
        events = iter([subprocess.TimeoutExpired(['ssh'], 30), RuntimeError('private VM command failed: 255'), 'owned\n' + old, 'owned\n' + new])
        def remote(command):
            self.assertEqual(command, 'cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id')
            value = next(events)
            if isinstance(value, Exception):
                raise value
            return value
        with patch('storage_native_readiness.time.sleep') as sleep:
            self.assertEqual(await_new_boot(remote, old, 'owned'), new)
            self.assertEqual(sleep.call_count, 3)

    def test_foreign_guest_or_later_boot_cannot_be_promoted(self):
        boot = '22222222-2222-2222-2222-222222222222'
        for output, expected in [('foreign\n' + boot, None), ('owned\n' + boot, '33333333-3333-3333-3333-333333333333')]:
            with self.subTest(output=output), self.assertRaises(AssertionError):
                await_new_boot(lambda _: output, 'old', 'owned', expected=expected)

    def test_unavailable_transport_keeps_existing_deadline(self):
        def remote(_):
            raise subprocess.TimeoutExpired(['ssh'], 30)
        with self.assertRaisesRegex(AssertionError, 'preserve original task'):
            await_new_boot(remote, 'old', 'owned', timeout=0)


if __name__ == '__main__':
    unittest.main()
