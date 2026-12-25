"""Bounded, test-only native signal and mount observation in E1's new guest."""
import json
from pathlib import Path
import re
import shlex
import time


class NativeObserver:
    def __init__(self, helper, started, boot, out, label, source, target):
        expected = {4: ('user-approved-E1-extra1-20261203', 28372), 5: ('user-approved-E1-extra2-20261204', 28472)}
        assert started['round'] in expected
        authorization, port = expected[started['round']]
        assert started['additionalRoundAuthorization'] == authorization
        assert started['dmi'] == 'QS-M5-ROOTQUAL-20261203' and started['sshPort'] == port
        assert helper.SSH[helper.SSH.index('-p') + 1] == str(port)
        assert re.fullmatch('[a-f0-9-]{36}', boot) and re.fullmatch('[a-z][a-z0-9-]{2,24}', label)
        assert all(re.fullmatch('/[A-Za-z0-9_./-]+', x) for x in [source, target])
        self.m, self.v, self.boot, self.out = helper, started, boot, Path(out)
        self.source, self.target = source, target
        self.instance = '/sys/kernel/debug/tracing/instances/qs-e1-' + label
        self.frames = []
        self.active = False
        self.begin_time = time.monotonic()
        self.fence()

    def fence(self):
        assert self.m.remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines() == [self.v['dmi'], self.boot]

    def start(self):
        self.fence()
        self.global_before = self.m.remote('cat /sys/kernel/debug/tracing/tracing_on\ncat /sys/kernel/debug/tracing/current_tracer')
        root = self.instance
        self.m.remote('test ! -e ' + root + ' && mkdir ' + root)
        self.active = True
        command = f'''set -eu
echo 0 > {root}/tracing_on
echo 64 > {root}/buffer_size_kb
echo 'sig == 9 || sig == 15 || sig == 10' > {root}/events/signal/signal_generate/filter
echo 'filename ~ "*/modprobe" || filename ~ "*/dockerd" || filename ~ "*/containerd" || filename ~ "*/rsync"' > {root}/events/sched/sched_process_exec/filter
echo 'comm == "dockerd" || comm == "containerd" || comm == "modprobe" || comm == "rsync"' > {root}/events/sched/sched_process_exit/filter
echo 1 > {root}/events/signal/signal_generate/enable
echo 1 > {root}/events/sched/sched_process_exec/enable
echo 1 > {root}/events/sched/sched_process_exit/enable
echo 1 > {root}/tracing_on
'''
        try:
            self.m.remote(command)
        except BaseException:
            self.finish()
            raise
        self.snapshot('before')

    def snapshot(self, phase):
        assert len(self.frames) < 100, 'bounded test observation reached; no mutation retry'
        self.fence()
        source, target = self.source, self.target
        mounts = "awk -v first=" + shlex.quote(source) + " -v second=" + shlex.quote(target) + " -v source_mount=" + shlex.quote(str(Path(source).parent)) + " -v target_mount=" + shlex.quote(str(Path(target).parent)) + " '$5==\"/\" || $5==\"/overlay\" || $5==\"/ext_overlay\" || $5==\"/mnt\" || $5==source_mount || $5==target_mount || $5==first || $5==second || index($5,first\"/\")==1 || index($5,second\"/\")==1'"
        command = r'''echo resource-memory
sed -n -e '/^MemAvailable:/p' -e '/^MemFree:/p' /proc/meminfo
cat /proc/loadavg
sed -n '/^oom_kill /p' /proc/vmstat
for resource in /proc/pressure/memory /proc/pressure/io /sys/fs/cgroup/memory.events; do
 test ! -f "$resource" || { echo "$resource"; cat "$resource"; }
done
echo host-namespace
readlink /proc/1/ns/mnt
MOUNTS /proc/1/mountinfo
for name in quickstart dockerd containerd containerd-shim-runc-v2 modprobe; do
 for pid in $(pidof "$name" || true); do
  test -d /proc/$pid || continue
  echo process:$name:$pid
  cat /proc/$pid/stat 2>/dev/null || true
  sed -n -e '/^Sig/p' -e '/^ShdPnd:/p' /proc/$pid/status 2>/dev/null || true
  if test "$name" = dockerd; then
   awk '/^Pid:|^SigPnd:|^ShdPnd:|^SigBlk:|^SigIgn:|^SigCgt:/ {print FILENAME, $0}' /proc/$pid/task/*/status 2>/dev/null || true
  fi
  for entry in ns/mnt root cwd exe; do printf '%s ' "$entry"; readlink /proc/$pid/$entry 2>/dev/null || true; done
  printf 'cmdline '; tr '\000' ' ' < /proc/$pid/cmdline 2>/dev/null || true; echo
  printf 'wchan '; cat /proc/$pid/wchan 2>/dev/null || true; echo
  cat /proc/$pid/stack 2>/dev/null || true
  MOUNTS /proc/$pid/mountinfo 2>/dev/null || true
 done
done
'''.replace('MOUNTS', mounts)
        raw = self.m.remote(command)
        self.frames.append({'phase': phase, 'seconds': round(time.monotonic() - self.begin_time, 3), 'facts': raw})
        (self.out / 'native-frames.json').write_text(json.dumps(self.frames, ensure_ascii=False, indent=2) + '\n')

    def finish(self):
        if not self.active:
            return
        self.fence()
        root = self.instance
        self.m.remote('echo 0 > ' + root + '/tracing_on')
        trace = self.m.remote('cat ' + root + '/trace')
        (self.out / 'native-signals.txt').write_text(trace)
        counts = re.search(r'entries-in-buffer/entries-written:\s*(\d+)/(\d+)', trace)
        events = ['signal/signal_generate', 'sched/sched_process_exec', 'sched/sched_process_exit']
        self.m.remote('set -eu\n' + '\n'.join('echo 0 > ' + root + '/events/' + event + '/enable' for event in events) + '\nrmdir ' + root)
        self.active = False
        after = self.m.remote('cat /sys/kernel/debug/tracing/tracing_on\ncat /sys/kernel/debug/tracing/current_tracer')
        assert after == self.global_before, 'global tracer settings must remain unchanged'
        report = {'status': 'captured-native-signal-and-mount-evidence-only', 'frames': len(self.frames),
                  'signalLines': [line for line in trace.splitlines() if 'signal_generate:' in line],
                  'globalTracerUnchanged': True, 'testInstanceRemoved': True,
                  'businessUnmountRequests': 0, 'businessServiceStarts': 0,
                  'traceComplete': bool(counts and counts[1] == counts[2])}
        (self.out / 'native-observer.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
        assert report['traceComplete'], 'signal history incomplete; retain evidence without claiming cause'
