#!/usr/bin/env python3
"""One native SIGUSR1 diagnostic in the exclusive M4c final cold-boot guest."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--before-boot', required=True)
    parser.add_argument('--out', type=Path, required=True)
    args = parser.parse_args()
    if not re.fullmatch('[a-f0-9-]{36}', args.before_boot):
        raise ValueError('exact old boot required')
    if args.out.exists():
        raise ValueError('new diagnostic file required')
    ssh = ['ssh', '-o', 'ConnectTimeout=3', '-i', os.environ['QS_M4_SSH_KEY'], '-o',
           'UserKnownHostsFile=' + os.environ['QS_M4_KNOWN_HOSTS'], '-o', 'StrictHostKeyChecking=yes',
           '-p', '24072', 'root@127.0.0.1']
    report = {'status': 'observing', 'signalSent': False, 'samples': []}

    def save():
        args.out.write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')

    def read(cmd):
        return subprocess.check_output(ssh + [cmd], timeout=12, stderr=subprocess.DEVNULL).decode().strip()

    def logs():
        raw = read('logread -e dockerd | tail -100')
        return [l for l in raw.splitlines() if re.search(r'loading plugin|starting containerd|serving.*address|successfully booted|failed to start containerd|received signal', l) and not re.search(r'password|authorization|credential|token', l, re.I)]

    first_seen = None
    deadline = time.monotonic() + 120
    try:
        while time.monotonic() < deadline:
            try:
                boot = read('cat /proc/sys/kernel/random/boot_id')
                if boot == args.before_boot:
                    time.sleep(1)
                    continue
                if read('cat /sys/class/dmi/id/product_serial') != 'QS-M4-EXTRA1-FINAL-20261130':
                    raise AssertionError('exclusive DMI changed')
                root = json.loads(read('cat /overlay/upper/etc/quickstart/sandbox/root.json'))
                if root['taskId'] != '537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf' or root['phase'] != 'active' or root['observedBootId'] != boot:
                    raise AssertionError('exact active managed root required')
                report['bootId'] = boot
                pid = read('cat /var/run/docker/containerd/containerd.pid')
                if not pid.isdecimal():
                    raise AssertionError('native containerd PID required')
                stat = read('cat /proc/' + pid + '/stat').rsplit(')', 1)[1].split()
                start = stat[19]
                command = read("tr '\\000' ' ' < /proc/" + pid + '/cmdline')
                exe = read('readlink /proc/' + pid + '/exe')
                if exe != '/usr/bin/containerd' or command.split() != ['containerd', '--config', '/var/run/docker/containerd/containerd.toml', '--log-level', 'debug']:
                    raise AssertionError('native debug containerd identity changed')
                report['samples'].append({'pid': int(pid), 'startTicks': start, 'state': stat[0], 'commandSHA256': hashlib.sha256(command.encode()).hexdigest(),
                                          'cpu': read('head -1 /proc/stat'), 'uptime': read('cat /proc/uptime')})
                report['startup'] = logs()
                save()
                if first_seen is None:
                    first_seen = time.monotonic()
                # Versioned upstream registers SIGUSR1 before logging this
                # message. Never signal a process still in earlier startup.
                ready_for_signal = any('starting containerd' in l for l in report['startup'])
                if ready_for_signal and time.monotonic() - first_seen >= 5:
                    check = 'test "$(awk \'{print $22}\' /proc/' + pid + '/stat)" = ' + start
                    check += ' && test "$(readlink /proc/' + pid + '/exe)" = /usr/bin/containerd'
                    check += ' && kill -USR1 ' + pid
                    read(check)
                    report['signalSent'] = True
                    report['signalPID'] = int(pid)
                    save()
                    for _ in range(5):
                        try:
                            stack = read('cat /tmp/containerd.' + pid + '.stacks.log')
                            frames = []
                            for line in stack.splitlines():
                                if line.startswith('goroutine ') or line.startswith('created by '):
                                    frames.append(re.sub(r'0x[0-9a-f]+', '[address]', line))
                                elif line.startswith('\t'):
                                    frames.append(line.strip().split(' +0x')[0])
                                elif '(' in line:
                                    frames.append(line[:line.rfind('(')] + '(arguments omitted)')
                            report['stackFrames'] = frames
                            report['status'] = 'captured'
                            save()
                            return
                        except subprocess.SubprocessError:
                            time.sleep(1)
            except (subprocess.SubprocessError, OSError, ValueError, KeyError):
                pass
            time.sleep(2)
        report['status'] = 'not-captured'
        report['startup'] = logs()
    finally:
        save()


if __name__ == '__main__':
    main()
