#!/usr/bin/env python3
"""Exercise the browser runners' real private-helper fences without any VM/API."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
DMI = 'QS-M5-CONSUMER-20261203'
BOOT = '11111111-2222-3333-4444-555555555555'
FENCE = 'cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id'


class ConsumerTransportTests(unittest.TestCase):
    def setup_files(self, root, wrong_boot=False):
        trace = root / 'trace'
        helper = root / 'helper.py'
        helper.write_text('import json\nfrom pathlib import Path\ndef remote(cmd):\n'
                          f' with Path({str(trace)!r}).open("a") as f: f.write(json.dumps(cmd)+"\\n")\n'
                          f' if cmd == {FENCE!r}: return {DMI + chr(10) + ("different-boot" if wrong_boot else BOOT)!r}\n'
                          ' assert cmd == "true", "unexpected remote command"\n return "transport-ready"\n')
        deployment = root / 'deployment.json'
        deployment.write_text(json.dumps({'status': 'passed-new-consumer-SDK-package-install-only',
                                         'dmi': DMI, 'bootId': BOOT, 'webPort': 27380}))
        return helper, deployment, trace

    def docker(self, wrong_boot):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            helper, deployment, trace = self.setup_files(root, wrong_boot)
            # Execute the declarations from the actual runner, including its
            # SSH adapter. No browser or HTTP request is started.
            source = (ROOT / 'scripts/ops/storage-docker-generic-live.cjs').read_text().split('(async()=>{', 1)[0]
            env = dict(os.environ, M3_OUT='unused', M3_SESSION_FILE='unused', M3_TARGET_FILE='unused',
                       M3_POOL_FIXTURE='unused', M3_DEPLOYMENT=str(deployment), M3_PRIVATE_HELPER=str(helper))
            result = subprocess.run(['node', '-e', source + '\nconsole.log(ssh("true"));'],
                                    env=env, text=True, capture_output=True, timeout=15)
            commands = [json.loads(line) for line in trace.read_text().splitlines()]
            return result, commands

    def test_docker_reads_same_boot_before_the_real_command(self):
        result, commands = self.docker(False)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.strip(), 'transport-ready')
        self.assertEqual(commands, [FENCE, 'true'])

    def test_docker_wrong_boot_never_runs_the_command(self):
        result, commands = self.docker(True)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(commands, [FENCE])

    def test_generic_cli_fences_before_fixture_validation_or_any_api(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            helper, deployment, trace = self.setup_files(root)
            fixture, session = root / 'fixture.json', root / 'session'
            fixture.write_text(json.dumps({'runID': 'deliberately-invalid-no-API-allowed'}))
            session.write_text('test-placeholder')
            env = dict(os.environ, M2_OUT=str(root / 'out'), M2_FIXTURE=str(fixture), M2_SESSION_FILE=str(session),
                       M2_DEPLOYMENT=str(deployment), M2_PRIVATE_HELPER=str(helper))
            result = subprocess.run(['node', str(ROOT / 'scripts/ops/storage-generic-live.cjs')],
                                    env=env, text=True, capture_output=True, timeout=15)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('m5-consumer-generic', result.stderr)
            self.assertEqual([json.loads(line) for line in trace.read_text().splitlines()], [FENCE])


if __name__ == '__main__':
    unittest.main()
