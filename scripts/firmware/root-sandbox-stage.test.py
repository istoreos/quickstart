#!/usr/bin/env python3
import importlib.util
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("stage", Path(__file__).with_name("root-sandbox-stage.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
baseline = Path(__file__).resolve().parents[2] / "docs/product/storage-sandbox-lvm-20261129/vm-rom-usr-sbin-mount_root.txt"


class StageTests(unittest.TestCase):
    def test_single_binary_stage_uses_quickstart_in_v6(self):
        import json
        with tempfile.TemporaryDirectory() as tmp:
            parent = Path(tmp)
            root = parent / 'firmware'
            root.mkdir()
            (root / '.qs-firmware-owned').touch()
            (root / 'lib/modules/6.6.144').mkdir(parents=True)
            backend, thin = parent / 'quickstart', parent / 'thin'
            backend.write_bytes(b'quickstart-single-binary')
            thin.write_bytes(b'thin-tool')
            for name in module.FILES_V6:
                target = root / name.lstrip('/')
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(baseline.read_bytes() if name == module.FILES_V6[0] else name.encode())
            module.stage(root, backend, thin, root_commit=True, single_binary=True)
            manifest = json.loads((root / 'usr/share/quickstart/root-sandbox.json').read_text())
            self.assertEqual(manifest['version'], 6)
            self.assertEqual(set(manifest['files']), set(module.FILES_V6))
            self.assertFalse((root / 'usr/libexec/quickstart-storage-guard').exists())
            self.assertEqual((root / 'usr/sbin/quickstart').read_bytes(), backend.read_bytes())
            script = (root / 'usr/sbin/mount_root').read_text()
            self.assertIn('/usr/sbin/quickstart storage-guard root-sandbox-prepare', script)
            self.assertIn('/rom/usr/sbin/quickstart storage-guard root-sandbox-verify', script)

    def test_v7_stage_uses_internal_command_and_rejects_separate_guard(self):
        import json
        with tempfile.TemporaryDirectory() as tmp:
            parent = Path(tmp)
            root = parent / 'firmware'
            root.mkdir()
            (root / '.qs-firmware-owned').touch()
            (root / 'lib/modules/6.6.144').mkdir(parents=True)
            backend, thin = parent / 'quickstart', parent / 'thin'
            backend.write_bytes(b'quickstart-v7')
            thin.write_bytes(b'thin-tool')
            for name in module.FILES_V6:
                target = root / name.lstrip('/')
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(baseline.read_bytes() if name == module.FILES_V6[0] else name.encode())
            with self.assertRaises(ValueError):
                module.stage(root, backend, thin, root_commit=True, internal_command=True)
            module.stage(root, backend, thin, root_commit=True, single_binary=True, internal_command=True)
            manifest = json.loads((root / 'usr/share/quickstart/root-sandbox.json').read_text())
            self.assertEqual(manifest['version'], 7)
            self.assertEqual(set(manifest['files']), set(module.FILES_V6))
            script = (root / 'usr/sbin/mount_root').read_text()
            self.assertIn('/usr/sbin/quickstart storage-internal root-sandbox-prepare', script)
            self.assertIn('/rom/usr/sbin/quickstart storage-internal root-sandbox-verify', script)
            self.assertNotIn('storage-guard ', script)

    def test_failed_managed_mount_never_replays_legacy_stage_markers(self):
        import subprocess
        patched = module.patch(baseline.read_text())
        # Run the real prepare_mnt shell flow with an occupied stage and a
        # rejecting guard. No host path is mounted, created or deleted.
        definitions = patched[:patched.rindex('[ -n "$1"')].replace('. /lib/functions/istoreos-boot.sh', ':').replace('/usr/libexec/quickstart-storage-guard', 'qs_guard')
        harness = r'''
qs_guard() { return 1; }
log() { :; }
prepare_primary_overlay() { :; }
prepare_primary_overlay_after_merge() { :; }
prepare_ext_overlay() { echo BAD_LEGACY_REPLAY; return 1; }
mountpoint() {
 case "$1" in
  -x) echo 8:3; return 0;;
  -d) echo 8:5; return 0;;
 esac
 [ "$2" = /tmp/extroot/overlay ]
}
mount() { echo "MOUNT $*"; }
umount() { :; }
rm() { :; }
touch() { :; }
mkdir() { :; }
sync() { :; }
prepare_mnt
'''
        def run(raw):
            return subprocess.run(['sh'], input=(raw + harness).encode(), stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=True).stdout.decode()
        trace = run(definitions)
        self.assertNotIn('BAD_LEGACY_REPLAY', trace)
        self.assertIn('upperdir=/overlay/upper', trace)
        # Mutation demonstrates that this feedback loop catches the unsafe path.
        unsafe = definitions.replace('[ "$QS_ROOT_SANDBOX_FAILED" != 1 ] && ', '')
        self.assertIn('BAD_LEGACY_REPLAY', run(unsafe))

    def test_complete_stage_keeps_executables_and_replaces_readonly_manifest(self):
        import hashlib
        import json
        with tempfile.TemporaryDirectory() as tmp:
            parent = Path(tmp)
            root = parent / "firmware"
            root.mkdir()
            (root / ".qs-firmware-owned").touch()
            (root / "lib/modules/6.6.144").mkdir(parents=True)
            (root / "lib/modules/!ventoy").mkdir()
            guard, thin = parent / "guard", parent / "thin"
            guard.write_bytes(b"guard-executable")
            thin.write_bytes(b"thin-check-executable")
            for name in module.FILES:
                target = root / name.lstrip("/")
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(baseline.read_bytes() if name == module.FILES[0] else name.encode())
            (root / 'usr/share').mkdir(parents=True,exist_ok=True)
            (root / 'usr/share').chmod(0o2775)
            for iteration in range(5):
                script = root / "usr/sbin/mount_root"
                script.write_bytes(baseline.read_bytes())
                module.stage(root, guard, thin, root_restore=iteration == 1, root_reset=iteration == 2, root_reset_config=iteration == 3, root_commit=iteration == 4)
                self.assertEqual((root / 'usr/share').stat().st_mode & 0o022,0)
                self.assertEqual((root / "usr/sbin/thin_check").read_bytes(), thin.read_bytes())
                manifest = json.loads((root / "usr/share/quickstart/root-sandbox.json").read_bytes())
                self.assertEqual(manifest["version"], iteration + 1)
                options = "index=off,nfs_export=off,metacopy=off,redirect_dir=nofollow"
                self.assertEqual((root / "usr/sbin/mount_root").read_text().count(options), 2 if iteration == 4 else 0)
                for name, expected in manifest["files"].items():
                    self.assertEqual(hashlib.sha256((root / name.lstrip("/")).read_bytes()).hexdigest(), expected)
                self.assertEqual(manifest["kernel"], "6.6.144")
                alias = root / 'usr/sbin/thin_metadata_size'
                self.assertEqual(alias.is_symlink(), iteration == 4)
                if iteration == 4:
                    self.assertEqual(alias.readlink(), Path('thin_check'))

    def test_estimator_entry_refuses_existing_other_target(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / '.qs-firmware-owned').touch()
            folder = root / 'usr/sbin'
            folder.mkdir(parents=True)
            (folder / 'thin_check').write_bytes(b'reviewed tool')
            (folder / 'thin_metadata_size').write_bytes(b'foreign estimator')
            with self.assertRaises(ValueError):
                module.stage_runtime_entry(root)
            self.assertEqual((folder / 'thin_metadata_size').read_bytes(), b'foreign estimator')

    def test_reviewed_script_keeps_legacy_path_and_inserts_fixed_owner_hooks(self):
        raw = baseline.read_text()
        import hashlib
        self.assertEqual(hashlib.sha256(raw.encode()).hexdigest(), module.BASE_SHA)
        patched = module.patch(raw)
        self.assertLess(patched.index("root-sandbox-prepare"), patched.index("block extroot"))
        self.assertLess(patched.index("root-sandbox-bind"), patched.index("do_mount_overlayfs()"))
        self.assertIn("10) ;;", patched)
        self.assertIn("/rom/usr/libexec/quickstart-storage-guard root-sandbox-verify", patched)
        self.assertIn("cp -a", patched)  # existing legacy behavior is retained
        import subprocess
        subprocess.run(["sh", "-n"], input=patched.encode(), check=True)
        with self.assertRaises(ValueError):
            module.patch(patched)

    def test_unowned_or_changed_tree_is_rejected_before_writes(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for marker in (False, True):
                if marker:
                    (root / ".qs-firmware-owned").touch()
                    (root / "usr/sbin").mkdir(parents=True)
                    (root / "usr/sbin/mount_root").write_text("foreign")
                with self.assertRaises(ValueError):
                    module.stage(root, root / "no-guard", root / "no-thin")
                self.assertFalse((root / "usr/share/quickstart/root-sandbox.json").exists())


if __name__ == "__main__":
    unittest.main()
