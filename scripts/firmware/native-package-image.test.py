#!/usr/bin/env python3
import hashlib
import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location('image', Path(__file__).with_name('native-package-image.py'))
image = importlib.util.module_from_spec(spec)
spec.loader.exec_module(image)


class NativeScopeTests(unittest.TestCase):
    def test_new_qualification_never_reuses_legacy_artifacts(self):
        for number in [1, 2, 3]:
            old, old_marker = image.native_scope('legacy-20261203', number)
            new, new_marker = image.native_scope('commit-source-20261204', number)
            self.assertNotEqual(old, new)
            self.assertNotEqual(old_marker, new_marker)
            self.assertEqual(new.name, 'm5-native-root-source-r' + str(number) + '-20261204')

    def test_foreign_scope_or_exhausted_attempt_refuses(self):
        for scope, number in [('other', 1), ('commit-source-20261204', 4), ('legacy-20261203', 0)]:
            with self.subTest(scope=scope, number=number), self.assertRaises(ValueError):
                image.native_scope(scope, number)


class ConffilePolicyTests(unittest.TestCase):
    def test_unchanged_maintainer_default_is_updated_to_candidate(self):
        old, new = b'old packaged default\n', b'new packaged default\n'
        for algorithm in ['md5', 'sha256']:
            with self.subTest(algorithm=algorithm):
                self.assertEqual(image.config_expected(old, hashlib.new(algorithm, old).hexdigest(), new), new)

    def test_customized_config_stops_before_forced_image_replacement(self):
        with self.assertRaisesRegex(ValueError, 'customized'):
            image.config_expected(b'local edits\n', hashlib.sha256(b'packaged default\n').hexdigest(), b'new default\n')

    def test_missing_or_invalid_record_does_not_authorize_replacement(self):
        for recorded in ['', 'unknown', 'x' * 64]:
            with self.subTest(recorded=recorded), self.assertRaisesRegex(ValueError, 'unverified'):
                image.config_expected(b'original\n', recorded, b'new\n')


if __name__ == '__main__':
    unittest.main()
