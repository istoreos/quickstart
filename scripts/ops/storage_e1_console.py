"""Framed serial access only to the new, explicitly authorized E1 guest."""
import os
from pathlib import Path
import re
import secrets
import socket
import time


def result_frame(raw, begin, end):
    match = re.search(r'(?:^|\n)' + re.escape(end) + r':([0-9]+)\r?(?:\n|$)', raw)
    if not match:
        return None
    start = raw.rfind(begin, 0, match.start())
    if start < 0:
        return None
    return int(match.group(1)), raw[start + len(begin):match.start()].strip('\r\n')


def run_console(v, command, *, expected_boot=None, mutation=False, timeout=20):
    assert os.geteuid() == 0, 'owned QEMU serial socket requires the existing root permission'
    assert v['round'] == 4 and v['additionalRoundAuthorization'] == 'user-approved-E1-extra1-20261203'
    assert v['dmi'] == 'QS-M5-ROOTQUAL-20261203'
    lab = Path(v['labPath'])
    assert lab == Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/m5-rootqual-r4-20261203')
    proc = Path('/proc') / str(v['pid'])
    assert os.readlink(proc / 'exe').endswith('/qemu-system-x86_64')
    fds = []
    for p in (proc / 'fd').iterdir():
        try:
            fds.append(os.readlink(p))
        except FileNotFoundError:
            pass
    assert all(str(lab / (name + '.qcow2')) in fds for name in ['base', 'batch', 'ui'])
    assert len(command) < 3000 and all(len(line) < 850 for line in command.splitlines()), 'keep each console line below the native line-editor limit'
    assert not mutation or expected_boot
    assert not expected_boot or re.fullmatch('[a-f0-9-]{36}', expected_boot)
    nonce = secrets.token_hex(6)
    begin, end = 'QS_E1_BEGIN_' + nonce, 'QS_E1_END_' + nonce
    guard = 'test "$(cat /sys/class/dmi/id/product_serial)" = ' + v['dmi']
    if expected_boot:
        guard += '; test "$(cat /proc/sys/kernel/random/boot_id)" = ' + expected_boot
    document = 'QS_E1_SCRIPT_' + nonce
    wrapped = "sh <<'" + document + "'\nset -e\nprintf '\\n" + begin + "\\n'\n" + guard + '\n' + command + '\n' + document + "\nqs_e1_rc=$?\nprintf '\\n" + end + ":%s\\n' \"$qs_e1_rc\"\n"
    assert len(wrapped) < 3800, 'bounded native TTY input required'
    with socket.socket(socket.AF_UNIX) as s:
        s.settimeout(.25)
        s.connect(str(lab / 's'))
        s.sendall(b'\n')
        initial = ''
        until = time.monotonic() + 2
        while time.monotonic() < until:
            try:
                initial += s.recv(65536).decode(errors='replace')
            except TimeoutError:
                pass
        assert 'root@' in initial or '# ' in initial, 'existing console shell not confirmed'
        s.sendall(wrapped.encode())
        raw = ''
        until = time.monotonic() + timeout
        while time.monotonic() < until:
            try:
                raw += s.recv(65536).decode(errors='replace')
            except TimeoutError:
                pass
            frame = result_frame(raw, begin, end)
            if frame:
                code, facts = frame
                assert code == 0, 'owned console command refused: ' + facts[-300:]
                return facts
    raise TimeoutError('original console outcome unknown; query it rather than replaying effects')
