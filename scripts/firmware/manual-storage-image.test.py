import hashlib
import importlib.util
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('manual', Path(__file__).with_name('manual-storage-image.py'))
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)

class ManualBoundaryTests(unittest.TestCase):
    def test_rounds_have_distinct_new_artifacts_outside_retained_SSD_images(self):
        roots = [m.manual_scope(i)[0] for i in [1, 2, 3]]
        self.assertEqual(len(set(roots)), 3)
        self.assertTrue(all(p.parent == m.MANUAL_WORK and p.parent != m.WORK for p in roots))
        for i in [0, 4]:
            with self.assertRaises(ValueError):m.manual_scope(i)

    def test_payload_bytes_must_stay_exact_before_compose(self):
        with tempfile.TemporaryDirectory() as d:
            tree = Path(d);(tree/'backend').write_bytes(b'exact');(tree/'backend').chmod(0o644)
            proof = {'payloadFiles': {'backend': hashlib.sha256(b'exact').hexdigest()}}
            m.validate_payload(proof, tree)
            (tree/'backend').write_bytes(b'changed')
            with self.assertRaises(AssertionError):m.validate_payload(proof, tree)

    def test_empty_escape_and_symlink_payloads_refuse(self):
        with tempfile.TemporaryDirectory() as d:
            tree = Path(d);(tree/'real').write_bytes(b'x');(tree/'link').symlink_to('real')
            for files in [{}, {'../outside': 'x'}, {'/outside': 'x'}, {'link': hashlib.sha256(b'x').hexdigest()}]:
                with self.subTest(files=files), self.assertRaises(AssertionError):m.validate_payload({'payloadFiles':files}, tree)

    def test_group_writable_parent_refuses_even_when_file_is_trusted(self):
        with tempfile.TemporaryDirectory() as d:
            tree = Path(d);parent = tree/'web';parent.mkdir();parent.chmod(0o755)
            entry = parent/'index.js';entry.write_bytes(b'x');entry.chmod(0o644)
            proof = {'payloadFiles': {'web/index.js': hashlib.sha256(b'x').hexdigest()}}
            m.validate_payload(proof, tree)
            parent.chmod(0o775)
            with self.assertRaises(AssertionError):m.validate_payload(proof, tree)

    def test_group_writable_copy_is_normalized_at_the_actual_copy_boundary(self):
        import shutil
        with tempfile.TemporaryDirectory() as d:
            root=Path(d);source=root/'source';source.mkdir();p=source/'index.js';p.write_bytes(b'actual frontend');p.chmod(0o664)
            proof={'payloadFiles':{'index.js':hashlib.sha256(p.read_bytes()).hexdigest()}}
            baseline=root/'old-copy';shutil.copytree(source,baseline)
            with self.assertRaises(AssertionError):m.validate_payload(proof,baseline)
            copied=root/'new-copy';m.copy_assets(source,copied)
            self.assertEqual((copied/'index.js').stat().st_mode & 0o777,0o644)
            m.validate_payload(proof,copied)

    def test_first_docker_fixture_requires_empty_data_and_exact_native_owner(self):
        with tempfile.TemporaryDirectory() as d:
            tree = Path(d);(tree/'etc/init.d').mkdir(parents=True);(tree/'etc/rc.d').mkdir()
            init = tree/'etc/init.d/dockerd';init.write_bytes(b'native owner')
            entry = tree/'etc/rc.d/S99dockerd';entry.symlink_to('../init.d/dockerd')
            proof = {'round':3, 'preservedOSFiles':{'etc/init.d/dockerd':m.sha(init)}}
            m.validate_initial_docker(proof, tree)
            entry.unlink()
            with self.assertRaises(AssertionError):m.validate_initial_docker(proof, tree)
            proof.update(initialDockerStartDeferred=True, initialDockerStartupTarget='../init.d/dockerd')
            m.validate_initial_docker(proof, tree)
            source = tree/'opt/docker';source.mkdir(parents=True);(source/'existing').write_bytes(b'keep')
            with self.assertRaises(AssertionError):m.validate_initial_docker(proof, tree)
            (source/'existing').unlink();init.write_bytes(b'changed owner')
            with self.assertRaises(AssertionError):m.validate_initial_docker(proof, tree)


class ManualConsoleTests(unittest.TestCase):
    def test_deep_image_directory_keeps_a_short_distinct_console(self):
        spec = importlib.util.spec_from_file_location('vm_manual', Path(__file__).parents[1] / 'ops/storage-gpt-batch-vm.py')
        vm = importlib.util.module_from_spec(spec);spec.loader.exec_module(vm)
        root = Path('/very-long-project-path/' + 'x' * 160)
        sockets = [vm.vm_console_path(root, True, i) for i in [1, 2, 3]]
        self.assertEqual(len(set(sockets)), 3)
        self.assertTrue(all(len(str(p).encode()) < 108 for p in sockets))
        self.assertEqual(vm.vm_console_path(root, False, 1), root / 's')
        with self.assertRaises(AssertionError):vm.vm_console_path(root, True, 4)

if __name__ == '__main__':unittest.main()
