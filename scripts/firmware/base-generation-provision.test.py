#!/usr/bin/env python3
import hashlib
import importlib.util
from pathlib import Path
import subprocess
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('provision', Path(__file__).with_name('base-generation-provision.py'))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
FW = 'a' * 64
UUID = '11111111-1111-4111-8111-111111111111'


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


class ProvisionTests(unittest.TestCase):
    def fixture(self, parent):
        (parent / '.qs-firmware-owned').write_text(module.MARKER + '\n')
        image = parent / 'base-new.ext4'
        with image.open('xb') as f:
            f.truncate(32 << 20)
        subprocess.run(['mke2fs', '-q', '-F', '-t', 'ext4', '-U', UUID, str(image)], check=True, capture_output=True)
        return image

    def test_new_copy_keeps_uuid_and_existing_payload_and_never_reseeds(self):
        with tempfile.TemporaryDirectory(prefix='qs-v5-provision-') as tmp:
            parent = Path(tmp)
            image = self.fixture(parent)
            payload = parent / 'anchor'
            payload.write_bytes(b'independent-existing-payload')
            module.debug(image, 'write ' + str(payload) + ' /anchor', write=True)
            record = module.seed_partition(image, FW, UUID)
            self.assertEqual(record['taskId'], FW)
            self.assertEqual(module.geometry(image), UUID)
            self.assertEqual(module.debug(image, 'cat /anchor'), payload.read_text())
            before = digest(image)
            with self.assertRaises(ValueError):
                module.seed_partition(image, FW, UUID)
            self.assertEqual(digest(image), before)

    def test_existing_root_or_generation_is_not_relabelled(self):
        for name in ['root', 'generation', 'registry']:
            with self.subTest(name=name), tempfile.TemporaryDirectory(prefix='qs-v5-provision-') as tmp:
                parent = Path(tmp)
                image = self.fixture(parent)
                for path in ['/upper', '/upper/etc', '/upper/etc/quickstart', '/upper/etc/quickstart/storage', '/upper/etc/quickstart/sandbox']:
                    module.debug(image, 'mkdir ' + path, write=True)
                payload = parent / 'prior'
                payload.write_text('{}')
                target = {'root': '/upper/etc/quickstart/sandbox/root.json', 'generation': module.RECORD, 'registry': '/upper/etc/quickstart/storage/system-volumes.json'}[name]
                module.debug(image, 'write ' + str(payload) + ' ' + target, write=True)
                before = digest(image)
                with self.assertRaises(ValueError):
                    module.seed_partition(image, FW, UUID)
                self.assertEqual(digest(image), before)

    def test_unknown_identity_unowned_or_linked_copy_is_unchanged(self):
        for mode in ['firmware', 'uuid', 'unowned', 'symlink', 'hardlink']:
            with self.subTest(mode=mode), tempfile.TemporaryDirectory(prefix='qs-v5-provision-') as tmp:
                parent = Path(tmp)
                image = self.fixture(parent)
                before = digest(image)
                selected = image
                if mode == 'unowned':
                    (parent / '.qs-firmware-owned').unlink()
                if mode == 'symlink':
                    selected = parent / 'link'
                    selected.symlink_to(image)
                if mode == 'hardlink':
                    (parent / 'hardlink').hardlink_to(image)
                with self.assertRaises(ValueError):
                    module.seed_partition(selected, 'bad' if mode == 'firmware' else FW, '22222222-2222-4222-8222-222222222222' if mode == 'uuid' else UUID)
                self.assertEqual(digest(image), before)

    def test_open_copy_is_rejected_before_offline_writes(self):
        with tempfile.TemporaryDirectory(prefix='qs-v5-provision-') as tmp:
            image = self.fixture(Path(tmp))
            before = digest(image)
            with image.open('rb'), self.assertRaises(subprocess.CalledProcessError):
                module.seed_partition(image, FW, UUID)
            self.assertEqual(digest(image), before)

    def test_generic_registry_keeps_original_inode_bytes_and_no_root_grant(self):
        with tempfile.TemporaryDirectory(prefix='qs-v5-provision-') as tmp:
            parent = Path(tmp)
            image = self.fixture(parent)
            for path in ['/upper', '/upper/etc', '/upper/etc/quickstart', '/upper/etc/quickstart/storage']:
                module.debug(image, 'mkdir ' + path, write=True)
            payload = parent / 'registry'
            payload.write_text('{"version":1,"pools":[{"id":"existing-generic-pool"}],"volumes":[{"id":"existing-generic-volume"}]}\n')
            target = '/upper/etc/quickstart/storage/system-volumes.json'
            module.debug(image, 'write ' + str(payload) + ' ' + target, write=True)
            module.debug(image, 'set_inode_field ' + target + ' mode 0100600', write=True)
            before = module.debug(image, 'stat ' + target), module.debug(image, 'cat ' + target)
            module.seed_partition(image, FW, UUID)
            self.assertEqual(before, (module.debug(image, 'stat ' + target), module.debug(image, 'cat ' + target)))
            self.assertFalse(module.exists(image, '/upper/etc/quickstart/sandbox/root.json'))


if __name__ == '__main__':
    unittest.main()
