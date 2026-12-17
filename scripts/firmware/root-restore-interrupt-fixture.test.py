#!/usr/bin/env python3
"""Fast real-shell/signal feedback for the lab-only watcher; all paths are private."""
import json
import argparse
import os
import subprocess
import shlex
import tempfile
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--rom-tree', type=Path)
    parser.add_argument('--fixture', type=Path, default=Path('scripts/firmware/fixtures/root-restore-interrupt.sh'))
    args = parser.parse_args()
    assert os.geteuid() == 0, 'root-owned private fixture required; never change production paths'
    source = args.fixture.read_text()
    for scenario in ['partial', 'possibly-buffered-complete', 'other-device', 'other-task']:
        with tempfile.TemporaryDirectory(prefix='qs-f3h-watch-', dir='/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work') as temporary:
            root = Path(temporary)
            control = root / 'control'
            control.mkdir()
            before, boot, task, point, dm = '11111111-1111-4111-8111-111111111111', '22222222-2222-4222-8222-222222222222', 'a' * 64, 'b' * 32, 'LVM-' + 'c' * 64
            values = {'dmi': 'QS-M4-INTERRUPT-20261201\n', 'serial': 'QS-M4-INTERRUPT-ROOT\n', 'boot': boot + '\n', 'memory': 'MemTotal: 491520 kB\n', 'mounts': '', 'sys/block/dm-0/dm/uuid': dm + '\n', 'sys/block/dm-0/stat': '0 0 0 0 4 0 8192 0 0 0 0\n'}
            for name, text in values.items():
                target = root / name
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(text)
            fixture = control / 'f3h-interrupt-fixture'
            fixture.write_text('\n'.join([before, task, point, dm if scenario != 'other-device' else 'LVM-' + 'd' * 64]) + '\n')
            fixture.chmod(0o600)
            changed = 1207959552 if scenario != 'possibly-buffered-complete' else 134217728
            intent = {'phase': 'requested', 'taskId': task if scenario != 'other-task' else 'e' * 64, 'pointId': point, 'changedBytes': changed}
            (control / 'root-restore.json').write_text(json.dumps(intent, separators=(',', ':')))
            guard = root / 'guard'
            guard.write_text('#!/bin/sh\nset -eu\nsleep 1\np=' + str(control / 'root-restore.json') + '\nsed "s/requested/writing/" "$p" > "$p.next"\nmv "$p.next" "$p"\nexec sleep 2\n')
            guard.chmod(0o700)
            patched = source
            replacements = {'/overlay/upper/etc/quickstart/storage': str(control), '/sys/class/dmi/id/product_serial': str(root / 'dmi'), '/sys/class/block/nvme0n1/device/serial': str(root / 'serial'), '/proc/sys/kernel/random/boot_id': str(root / 'boot'), '/proc/meminfo': str(root / 'memory'), '/proc/self/mountinfo': str(root / 'mounts'), '/sys/block/': str(root / 'sys/block') + '/', '/usr/libexec/quickstart-storage-guard': str(guard)}
            for original, replacement in replacements.items():
                patched = patched.replace(original, replacement)
            # Shorten only the watchdog bound for fast caller timing feedback.
            patched = patched.replace('"$attempt" -lt 12000', '"$attempt" -lt 50').replace('"$attempt" -lt 420', '"$attempt" -lt 50')
            shell = ['sh']
            prefix = 'sync() { :; }\n'
            if args.rom_tree:
                rom = args.rom_tree.resolve(strict=True)
                shell = [str(rom / 'lib/libc.so'), '--library-path', str(rom / 'lib') + ':' + str(rom / 'usr/lib'), str(rom / 'bin/busybox'), 'sh']
                prefix += 'sleep() { ' + ' '.join(shlex.quote(p) for p in shell[:-1]) + ' sleep "$@"; }\n'
            program = prefix + patched + '\nqs_interrupt_copy_fixture\nprintf "RC=%s\\n" "$?"\n'
            result = subprocess.run(shell, input=program, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=8)
            expected = 'RC=1' if scenario in ['partial', 'other-task'] else 'RC=0'
            assert expected in result.stdout.splitlines(), (scenario, result.stdout, result.stderr)
            assert (control / 'f3h-interrupt-kill.txt').exists() == (scenario == 'partial'), (scenario, result.stdout, result.stderr)
            if scenario == 'partial':
                proof = (control / 'f3h-interrupt-kill.txt').read_text().splitlines()
                assert proof == [boot, task, point, dm, '8192', str(changed), '491520']
            print('PASS', scenario)
    print('Private-path shell and signal fixture checks passed; no real disk or VM accessed')


if __name__ == '__main__':
    main()
