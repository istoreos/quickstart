#!/usr/bin/env python3
"""Stage the iStoreOS DiskMan mount-identity compatibility fix in a root tree."""

import argparse
import os
import stat
import tempfile
from pathlib import Path


RELATIVE_PATH = Path("usr/lib/lua/luci/model/diskman.lua")
MARKER = "-- quickstart-diskman-mountinfo-v1"
MOUNTS_LINE = 'local mounts = luci.util.exec(d.command.mount .. " 2>/dev/null") or ""\n'
FUNCTION_START = "local get_mount_point = function(partition)\n"
FUNCTION_END = "\nend\n\n-- return used, free, usage"

REPLACEMENT = r'''-- quickstart-diskman-mountinfo-v1
local mount_unescape = function(path)
  return (path:gsub("\\040", " "):gsub("\\011", "\t"):gsub("\\012", "\n"):gsub("\\134", "\\"))
end

local get_mount_point = function(partition)
  local mount_point
  local block_dev = nixio.fs.readfile("/sys/class/block/"..partition.."/dev")
  block_dev = block_dev and block_dev:match("^(%d+:%d+)")
  if block_dev then
    for line in mountinfo:gmatch("[^\n]+") do
      local major_minor, target = line:match("^%d+ %d+ ([^ ]+) [^ ]+ ([^ ]+)")
      if major_minor == block_dev then
        target = mount_unescape(target)
        mount_point = (mount_point and (mount_point .. " ") or "") .. target
      end
    end
  end
  if mount_point then return mount_point end

  -- Compatibility fallback for old kernels and non-block pseudo devices.
  for m in mounts:gmatch("/dev/"..partition.." on ([^ ]*)") do
    mount_point = (mount_point and (mount_point .. " ") or "") .. m
  end
  if mount_point then return mount_point end

  if swaps:match("\n/dev/" .. partition .. "%s") then return "swap" end
  return is_raid_member(partition)
end'''


def atomic_write(path: Path, content: str, mode: int) -> None:
    descriptor, temporary = tempfile.mkstemp(prefix=".diskman.lua.quickstart-", dir=path.parent)
    try:
        os.fchmod(descriptor, mode)
        with os.fdopen(descriptor, "w") as stream:
            stream.write(content)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
        directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def stage(root: Path) -> None:
    root = root.resolve()
    target = root / RELATIVE_PATH
    info = target.lstat()
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode) or info.st_size > 512 * 1024:
        raise RuntimeError("DISKMAN_SOURCE_UNSAFE")
    source = target.read_text()
    if MARKER in source:
        return
    if source.count(MOUNTS_LINE) != 1 or source.count(FUNCTION_START) != 1 or source.count(FUNCTION_END) != 1:
        raise RuntimeError("DISKMAN_SOURCE_UNSUPPORTED")
    source = source.replace(MOUNTS_LINE, MOUNTS_LINE + 'local mountinfo = nixio.fs.readfile("/proc/self/mountinfo") or ""\n', 1)
    start = source.index(FUNCTION_START)
    end = source.index(FUNCTION_END, start)
    source = source[:start] + REPLACEMENT + source[end + len("\nend") :]
    atomic_write(target, source, stat.S_IMODE(info.st_mode))


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", type=Path, required=True)
    arguments = parser.parse_args()
    stage(arguments.root)


if __name__ == "__main__":
    main()
