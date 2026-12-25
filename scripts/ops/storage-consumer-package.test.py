#!/usr/bin/env python3
import importlib.util
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('installer', Path(__file__).with_name('storage-consumer-package-live.py'))
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)
vm_spec = importlib.util.spec_from_file_location('vm', Path(__file__).with_name('storage-gpt-batch-vm.py'))
vm = importlib.util.module_from_spec(vm_spec)
vm_spec.loader.exec_module(vm)


class NativeStopSafetyTests(unittest.TestCase):
    def setUp(self):
        evidence = Path(__file__).resolve().parents[2] / 'docs/product/storage-production-20261130/M5/consumer-continuity/root-package/q1-stop-r2/review.json'
        self.probe = json.loads(evidence.read_text())

    def test_actual_reproduced_native_stop_is_rejected_before_installation(self):
        with self.assertRaisesRegex(RuntimeError, 'PACKAGE_LIVE_FSTAB_STOP_UNSAFE'):
            installer.require_safe_package_stop(self.probe['before']['mountinfo'],
                                                 self.probe['nativeInputs']['blockMountPrerm'],
                                                 self.probe['nativeInputs']['fstabInit'])

    def test_missing_backing_and_unknown_prerm_remain_closed(self):
        for mountinfo, prerm, reason in [(self.probe['after']['mountinfo'], '#!/bin/sh\nexit 0\n', 'PACKAGE_ROOT_BACKING_UNVERIFIED'),
                                       (self.probe['before']['mountinfo'], '#!/bin/sh\nrun_unknown_hook\n', 'PACKAGE_PRERM_UNVERIFIED')]:
            with self.subTest(reason=reason), self.assertRaisesRegex(RuntimeError, reason):
                installer.require_safe_package_stop(mountinfo, prerm, self.probe['nativeInputs']['fstabInit'])

    def test_only_exact_inert_old_prerm_can_pass_this_stop_check(self):
        installer.require_safe_package_stop(self.probe['before']['mountinfo'], '#!/bin/sh\nexit 0\n', self.probe['nativeInputs']['fstabInit'])


class VMResourceLimitTests(unittest.TestCase):
    def test_new_family_never_extends_the_authorized_consumer_or_root_rounds(self):
        factory = Path(__file__).with_name('storage-gpt-batch-vm.py')
        cases = [['--milestone', 'root-package', '--round', '4'],
                 ['--milestone', 'root-maintenance', '--round', '4'],
                 ['--milestone', 'root-maintenance', '--round', '1', '--authorized-copy-extra1'],
                 ['--milestone', 'root-maintenance', '--round', '1', '--authorized-copy-extra2'],
                 ['--milestone', 'root-maintenance', '--round', '1', '--authorized-consumer-extra1'],
                 ['--milestone', 'root-package', '--round', '1', '--authorized-consumer-extra1'],
                 ['--milestone', 'consumer', '--round', '4'],
                 ['--milestone', 'consumer', '--round', '5', '--authorized-consumer-extra1'],
                 ['--milestone', 'root-qualified', '--round', '4'],
                 ['--milestone', 'root-qualified', '--round', '1'],
                 ['--milestone', 'root-qualified', '--round', '1', '--authorized-consumer-extra1'],
                 ['--milestone', 'root-qualified', '--round', '5', '--authorized-copy-extra1'],
                 ['--milestone', 'root-package', '--round', '4', '--authorized-copy-extra1'],
                 ['--milestone', 'consumer', '--round', '4', '--authorized-copy-extra1'],
                 ['--milestone', 'gpt', '--round', '4', '--authorized-copy-extra1'],
                 ['--milestone', 'root-qualified', '--round', '4', '--authorized-copy-extra1'],
                 ['--milestone', 'root-qualified', '--round', '6', '--authorized-copy-extra2'],
                 ['--milestone', 'root-qualified', '--round', '4', '--authorized-copy-extra2'],
                 ['--milestone', 'consumer', '--round', '5', '--authorized-copy-extra2'],
                 ['--milestone', 'root-package', '--round', '5', '--authorized-copy-extra2'],
                 ['--milestone', 'gpt', '--round', '5', '--authorized-copy-extra2'],
                 ['--milestone', 'root-qualified', '--round', '5', '--authorized-copy-extra1', '--authorized-copy-extra2'],
                 ['--milestone', 'root-qualified', '--round', '5', '--authorized-copy-extra2']]
        with tempfile.TemporaryDirectory() as directory:
            for index, args in enumerate(cases):
                out = Path(directory) / str(index)
                with self.subTest(args=args):
                    result = subprocess.run(['python3', str(factory), *args, '--out', str(out)], capture_output=True, text=True, timeout=5)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn('AssertionError', result.stderr)
                    self.assertFalse(out.exists())

    def test_copy_extra1_authorizes_only_one_new_resource(self):
        for number in range(1, 12):
            self.assertEqual(vm.root_qualified_round(number, False), number <= 3)
            self.assertEqual(vm.root_qualified_round(number, True), number == 4)
            self.assertEqual(vm.root_qualified_round(number, False, True), number == 5)
            self.assertFalse(vm.root_qualified_round(number, True, True))

    def test_actual_Q3_artifact_rejects_old_P1_review_before_VM_allocation(self):
        base = Path(__file__).resolve().parents[2] / 'docs/product/storage-production-20261130/M5/consumer-continuity'
        installed = base / 'root-package/q3/a-native-r3/review.json'
        firmware = json.loads((base / 'root-package/q3/b-artifact-r3/review.json').read_text())
        doc = json.loads(installed.read_text())
        digest = hashlib.sha256(installed.read_bytes()).hexdigest()
        correct = hashlib.sha256((base / 'p2-extra1/package-review.json').read_bytes()).hexdigest()
        wrong = hashlib.sha256((base / 'p1/package-review-r3.json').read_bytes()).hexdigest()
        vm.require_native_package_binding(firmware, doc, digest, correct)
        with self.assertRaisesRegex(AssertionError, 'not the one installed'):
            vm.require_native_package_binding(firmware, doc, digest, wrong)

    def test_native_scope_cannot_be_relabelled_after_install(self):
        firmware = {'packageInstallProofSHA256': 'installed', 'qualification': 'commit-source-20261204'}
        installed = {'status': 'passed-native-offline-SDK-install-only', 'packageReviewSHA256': 'review', 'qualification': 'commit-source-20261204'}
        vm.require_native_package_binding(firmware, installed, 'installed', 'review')
        with self.assertRaisesRegex(AssertionError, 'scopes differ'):
            vm.require_native_package_binding(firmware, {**installed, 'qualification': 'legacy-20261203'}, 'installed', 'review')

    def test_lab_admission_keeps_memory_and_SSD_reserves(self):
        gib = 1024**3
        vm.require_lab_headroom(5 * gib, 29 * gib, 1024)
        vm.require_lab_headroom(5 * gib, 29 * gib, 512)
        for available, free in [(2 * gib, 40 * gib), (5 * gib - 1, 40 * gib), (6 * gib, 29 * gib - 1)]:
            with self.subTest(available=available, free=free), self.assertRaises(AssertionError):
                vm.require_lab_headroom(available, free, 1024)


class NativeStatusTests(unittest.TestCase):
    def test_copied_hold_before_and_after_explicit_install_attempt(self):
        fields = {'Package': 'dockerd', 'Version': '27.3.1-r4', 'Architecture': 'x86_64'}
        for flags in ['hold', 'hold,user', 'user,hold']:
            with self.subTest(flags=flags):
                self.assertTrue(installer.copied_docker_status({**fields, 'Status': 'install ' + flags + ' installed'}))
        for changes in [{'Status': 'install hold,reinstreq installed'}, {'Status': 'install hold unpacked'},
                        {'Status': 'install user installed'}, {'Package': 'containerd'},
                        {'Version': '27.3.1-r3'}, {'Architecture': 'aarch64'}]:
            with self.subTest(changes=changes):
                self.assertFalse(installer.copied_docker_status({**fields, 'Status': 'install hold installed', **changes}))

    def test_actual_opkg_user_flag_is_an_installed_package(self):
        expected = {'Version': '0.18.1-test20261203-r1', 'Architecture': 'x86_64'}
        self.assertTrue(installer.installed_status({**expected, 'Status': 'install user installed'}, expected))

    def test_hold_is_not_silently_accepted_as_new_fixture_install(self):
        expected = {'Version': '27.3.1-r4', 'Architecture': 'x86_64'}
        self.assertFalse(installer.installed_status({**expected, 'Status': 'install hold,user installed'}, expected))

    def test_incomplete_wrong_version_and_wrong_architecture_stop(self):
        expected = {'Version': '27.3.1-r4', 'Architecture': 'x86_64'}
        for changes in [{'Status': 'install user unpacked'}, {'Status': 'install reinstreq installed'},
                        {'Version': '27.3.1-r3'}, {'Architecture': 'aarch64'}]:
            with self.subTest(changes=changes):
                self.assertFalse(installer.installed_status({**expected, 'Status': 'install ok installed', **changes}, expected))


if __name__ == '__main__':
    unittest.main()
