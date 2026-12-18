#!/usr/bin/env python3
"""Compose a NEW disposable VM artifact; no live block device is accepted.

Retain the original boot partition, base EXT4 bytes, GUIDs and source artifact.
Only the new copy's ROM payload changes; no partition is moved or resized.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import stat
import struct
import zlib

SECTOR = 512


def read_gpt(file):
    size = os.fstat(file.fileno()).st_size
    if size % SECTOR:
        raise ValueError("sector alignment")
    file.seek(SECTOR)
    header = bytearray(file.read(SECTOR))
    if header[:8] != b"EFI PART" or struct.unpack_from("<I", header, 12)[0] != 92:
        raise ValueError("reviewed GPT header required")
    stored = struct.unpack_from("<I", header, 16)[0]
    struct.pack_into("<I", header, 16, 0)
    if zlib.crc32(header[:92]) != stored:
        raise ValueError("header CRC")
    current, backup, first, last = struct.unpack_from("<QQQQ", header, 24)
    entries_lba, count, entry_size, crc = struct.unpack_from("<QIII", header, 72)
    if (current, entries_lba, count, entry_size) != (1, 2, 128, 128) or backup >= size // SECTOR or backup < 34:
        raise ValueError("reviewed GPT geometry required")
    if first != 34 or last != backup - 33:
        raise ValueError("GPT usable range")
    # The copied iStoreOS image has zero padding after its backup GPT. Verify
    # that padding rather than treating it as partition data. Both the source
    # and the new artifact retain the original GPT location and padding.
    file.seek((backup + 1) * SECTOR)
    while True:
        padding = file.read(4 * 1024 * 1024)
        if not padding:
            break
        if padding.strip(b"\0"):
            raise ValueError("nonzero payload after backup GPT")
    file.seek(entries_lba * SECTOR)
    entries = bytearray(file.read(count * entry_size))
    if zlib.crc32(entries) != crc:
        raise ValueError("entries CRC")
    file.seek(backup * SECTOR)
    secondary = bytearray(file.read(SECTOR))
    stored = struct.unpack_from("<I", secondary, 16)[0]
    struct.pack_into("<I", secondary, 16, 0)
    if secondary[:8] != b"EFI PART" or zlib.crc32(secondary[:92]) != stored:
        raise ValueError("backup header CRC")
    if secondary[56:72] != header[56:72]:
        raise ValueError("backup disk GUID")
    if struct.unpack_from("<QQQQ", secondary, 24) != (backup, 1, first, last):
        raise ValueError("backup geometry")
    secondary_lba = struct.unpack_from("<Q", secondary, 72)[0]
    if secondary_lba != backup - 32 or struct.unpack_from("<III", secondary, 80) != (128, 128, crc):
        raise ValueError("backup entries geometry")
    file.seek(secondary_lba * SECTOR)
    if file.read(16384) != entries:
        raise ValueError("backup entries drift")
    parts = {}
    for n in range(128):
        entry = entries[n * 128:(n + 1) * 128]
        if entry[:16] != bytes(16):
            start, end = struct.unpack_from("<QQ", entry, 32)
            if start < first or end < start or end > last:
                raise ValueError("partition bounds")
            parts[n + 1] = (start, end)
    ordered = sorted(parts.values())
    if any(b[0] <= a[1] for a, b in zip(ordered, ordered[1:])):
        raise ValueError("partition overlap")
    return size, header, entries, parts


def transfer(src, dest, start, length, target):
    src.seek(start)
    dest.seek(target)
    digest = hashlib.sha256()
    while length:
        chunk = src.read(min(length, 4 * 1024 * 1024))
        if not chunk:
            raise ValueError("short source")
        digest.update(chunk)
        # Sparse output is safe only in a brand-new zero-filled regular file.
        if chunk.strip(b"\0"):
            dest.write(chunk)
        else:
            dest.seek(len(chunk), os.SEEK_CUR)
        length -= len(chunk)
    return digest.hexdigest()


def digest_range(file, start, length):
    file.seek(start)
    digest = hashlib.sha256()
    while length:
        chunk = file.read(min(length, 4 * 1024 * 1024))
        if not chunk:
            raise ValueError("short readback")
        digest.update(chunk)
        length -= len(chunk)
    return digest.hexdigest()


def compose(source, rom, output):
    for path in (source, rom):
        if path.is_symlink() or not stat.S_ISREG(path.stat().st_mode):
            raise ValueError("regular offline input required")
    parent = output.parent.resolve(strict=True)
    if not (parent / ".qs-firmware-owned").is_file() or parent in (Path("/"), Path("/rom")):
        raise ValueError("owned artifact output directory required")
    with source.open("rb") as src:
        size, header, entries, parts = read_gpt(src)
        if set(parts) != {1, 2, 3, 128} or parts[2][1] + 1 != parts[3][0]:
            raise ValueError("dedicated iStoreOS lab layout required")
        if max(parts[1][1], parts[128][1]) >= parts[2][0]:
            raise ValueError("boot partition overlap")
        rom_start = parts[2][0] * SECTOR
        rom_bytes = (parts[2][1] - parts[2][0] + 1) * SECTOR
        if rom.stat().st_size > rom_bytes:
            raise ValueError("new ROM does not fit; firmware layout decision required")
        fd = os.open(output, os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
        with os.fdopen(fd, "w+b") as dest:
            dest.truncate(size)
            source_sha = transfer(src, dest, 0, size, 0)
            with rom.open("rb") as payload:
                rom_sha = transfer(payload, dest, 0, rom.stat().st_size, rom_start)
            dest.write(bytes(rom_bytes - rom.stat().st_size))
            dest.flush()
            os.fsync(dest.fileno())
            actual_size, actual_header, actual_entries, actual_parts = read_gpt(dest)
            if (actual_size, actual_header, actual_entries, actual_parts) != (size, header, entries, parts):
                raise ValueError("GPT changed")
            for start, length in ((0, rom_start), (rom_start + rom_bytes, size - rom_start - rom_bytes)):
                if digest_range(src, start, length) != digest_range(dest, start, length):
                    raise ValueError("bytes outside ROM changed")
            boot_hashes = {str(n): digest_range(dest, parts[n][0] * SECTOR, (parts[n][1] - parts[n][0] + 1) * SECTOR) for n in (1, 128)}
            base_sha = digest_range(dest, parts[3][0] * SECTOR, (parts[3][1] - parts[3][0] + 1) * SECTOR)
    return {"kind": "owned-offline-firmware-artifact", "bytes": size,
            "sourceSHA256": source_sha, "basePayloadSHA256": base_sha, "romSHA256": rom_sha,
            "bootPayloadSHA256": boot_hashes, "outsideROMUnchanged": True,
            "sourcePreserved": True, "coldBootVerified": False}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--rom", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    print(json.dumps(compose(args.source, args.rom, args.output)))
