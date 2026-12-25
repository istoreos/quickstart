#!/usr/bin/env python3
import importlib.util
from pathlib import Path
import struct
import tempfile
import unittest
import uuid
import zlib

spec = importlib.util.spec_from_file_location("compose", Path(__file__).with_name("compose-sandbox-lab.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


def fixture(path):
    size = 2 * 1024 * 1024
    parts = {1: (64, 127), 2: (128, 511), 3: (512, 1535), 128: (34, 63)}
    entries = bytearray(16384)
    for number, (start, end) in parts.items():
        offset = (number - 1) * 128
        entries[offset:offset + 16] = uuid.uuid4().bytes_le
        entries[offset + 16:offset + 32] = uuid.uuid4().bytes_le
        struct.pack_into("<QQQ", entries, offset + 32, start, end, number)
        entries[offset + 56:offset + 64] = f"p{number:03}".encode("utf-16le")
    header = bytearray(512)
    header[:8] = b"EFI PART"
    struct.pack_into("<IIIIQQQQ", header, 8, 65536, 92, 0, 0, 1, size // 512 - 1, 34, size // 512 - 34)
    header[56:72] = uuid.uuid4().bytes_le
    struct.pack_into("<QIII", header, 72, 2, 128, 128, zlib.crc32(entries))
    secondary = bytearray(header)
    struct.pack_into("<QQ", secondary, 24, size // 512 - 1, 1)
    struct.pack_into("<Q", secondary, 72, size // 512 - 33)
    for value in (header, secondary):
        struct.pack_into("<I", value, 16, zlib.crc32(value[:92]))
    with path.open("wb") as f:
        f.truncate(size)
        mbr = bytearray(512)
        mbr[450] = 0xEE
        mbr[510:] = b"\x55\xaa"
        for offset, raw in ((0, mbr), (512, header), (1024, entries), (size - 33 * 512, entries), (size - 512, secondary)):
            f.seek(offset)
            f.write(raw)
        for number, (start, end) in parts.items():
            f.seek(start * 512)
            f.write(bytes([number]) * ((end - start + 1) * 512))
    return entries


class ComposeTests(unittest.TestCase):
    def test_copied_image_padding_is_verified_and_source_is_not_repaired(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / 'source.raw'
            fixture(source)
            with source.open('ab') as f:
                f.write(bytes(4096))
            with source.open('rb') as f:
                module.read_gpt(f)
            with source.open('ab') as f:
                f.write(b'x' * 512)
            with source.open('rb') as f:
                with self.assertRaisesRegex(ValueError, 'nonzero payload'):
                    module.read_gpt(f)

    def test_new_artifact_preserves_guids_boot_and_base_and_source(self):
        with tempfile.TemporaryDirectory() as tmp:
            parent = Path(tmp)
            (parent / ".qs-firmware-owned").touch()
            source, rom, output = [parent / name for name in ("source.raw", "rom.squashfs", "new.raw")]
            entries = fixture(source)
            before = source.read_bytes()
            rom.write_bytes(b"new immutable ROM" * 1024)
            result = module.compose(source, rom, output)
            self.assertEqual(source.read_bytes(), before)
            self.assertFalse(result["coldBootVerified"])
            with output.open("rb") as f:
                _, _, actual, parts = module.read_gpt(f)
                self.assertEqual(parts[3], (512, 1535))
                self.assertEqual(actual, entries)
                for index in range(128):
                    # Only the two known partitions' start/end bounds change.
                    self.assertEqual(actual[index * 128:index * 128 + 32], entries[index * 128:index * 128 + 32])
                    self.assertEqual(actual[index * 128 + 48:(index + 1) * 128], entries[index * 128 + 48:(index + 1) * 128])
            with self.assertRaises(FileExistsError):
                module.compose(source, rom, output)

    def test_bad_gpt_and_block_like_symlink_rejected_without_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            parent = Path(tmp)
            (parent / ".qs-firmware-owned").touch()
            source, rom, output = [parent / name for name in ("source.raw", "rom.squashfs", "new.raw")]
            fixture(source)
            rom.write_bytes(b"rom")
            with source.open("r+b") as f:
                f.seek(1024)
                f.write(b"bad")
            with self.assertRaises(ValueError):
                module.compose(source, rom, output)
            self.assertFalse(output.exists())


if __name__ == "__main__":
    unittest.main()
