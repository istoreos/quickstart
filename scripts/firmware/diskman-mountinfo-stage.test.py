import importlib.util
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("diskman-mountinfo-stage.py")


class DiskmanMountinfoStageTest(unittest.TestCase):
    def load_module(self):
        spec = importlib.util.spec_from_file_location("diskman_mountinfo_stage", MODULE_PATH)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    def fixture(self, root: Path) -> Path:
        target = root / "usr/lib/lua/luci/model/diskman.lua"
        target.parent.mkdir(parents=True)
        target.write_text(
            'local mounts = luci.util.exec(d.command.mount .. " 2>/dev/null") or ""\n'
            'local swaps = nixio.fs.readfile("/proc/swaps") or ""\n'
            "local get_mount_point = function(partition)\n"
            "  local mount_point\n"
            '  for m in mounts:gmatch("/dev/"..partition.." on ([^ ]*)") do\n'
            '    mount_point = (mount_point and (mount_point .. " ")  or "") .. m\n'
            "  end\n"
            "  if mount_point then return mount_point end\n"
            "  -- result = luci.sys.exec('cat /proc/mounts')\n"
            "\n"
            '  if swaps:match("\\n/dev/" .. partition .. "%s") then return "swap" end\n'
            "  return is_raid_member(partition)\n"
            "\n"
            "end\n"
            "\n"
            "-- return used, free, usage\n"
        )
        return target

    def test_stage_uses_major_minor_and_is_idempotent(self):
        module = self.load_module()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            target = self.fixture(root)
            module.stage(root)
            patched = target.read_text()
            self.assertIn('/proc/self/mountinfo', patched)
            self.assertIn('/sys/class/block/"..partition.."/dev', patched)
            self.assertIn('major_minor == block_dev', patched)
            self.assertIn('mount_unescape(target)', patched)
            module.stage(root)
            self.assertEqual(target.read_text(), patched)

    def test_stage_fails_closed_on_unknown_diskman_source(self):
        module = self.load_module()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            target = self.fixture(root)
            target.write_text("return {}\n")
            with self.assertRaisesRegex(RuntimeError, "DISKMAN_SOURCE_UNSUPPORTED"):
                module.stage(root)
            self.assertEqual(target.read_text(), "return {}\n")


if __name__ == "__main__":
    unittest.main()
