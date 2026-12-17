#!/usr/bin/env python3
"""Controller-only regression; no VM, storage command or reboot is executed."""
import importlib.util
import json
from pathlib import Path
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).with_name('storage-api-identity-reboot.py')
spec = importlib.util.spec_from_file_location('reboot_gate', SCRIPT)
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


class FakeGate:
    def __init__(self):
        self.private, self.r, self.calls, self.done = {}, {}, [], False
        self.volume = {'id': 'one', 'uuid': 'lv-one', 'fsUUID': 'fs-one', 'mountPoint': '/mnt/test'}
        self.registry = json.dumps({'volumes': [self.volume]})
        self.lv = {'id': 'lv:lv-one', 'kind': 'lv', 'owner': 'system', 'mounts': ['/mnt/test'], 'capacity': {'blockBytes': '134217728'}, 'details': {'systemOwnershipState': 'verified'}}
        self.fs = {'kind': 'filesystem', 'parents': ['lv:lv-one'], 'identity': {'uuid': 'fs-one'}, 'capacity': {'filesystemBytes': '134217728'}}

    def snapshot(self):
        return {'resources': [self.lv, self.fs, {'kind': 'disk', 'currentPath': '/dev/sdc', 'identity': {'key': 'new', 'scope': 'boot', 'bootId': 'new'}}]}

    def remote(self, command):
        if command == 'cat /etc/quickstart/storage/system-volumes.json':
            return self.registry
        if command.startswith('sha256sum /mnt/test/'):
            return 'digest  file'
        if command.startswith('stat -c %i:%h '):
            return '13:2'
        return {'sha256sum /etc/quickstart/storage/tasks/*.json': 'tasks', 'sha256sum /etc/config/fstab': 'config',
                'uci -q get fstab.quickstart_storage_fsone.enabled': '0', 'dmesg': ''}[command]

    def api(self, route, body=None):
        if route == 'layout/apply/':
            raise RuntimeError('old plan rejected')
        if route.startswith('task-by-key/'):
            return {'state': 'not-found'}
        assert route == 'lvm/plans/'
        return body

    def submit(self, label, route, preview):
        assert route == 'layout/apply/'
        kind = preview['operations'][0]['kind']
        self.calls.append(kind)
        if kind == 'grow-system-volume':
            self.lv['capacity']['blockBytes'] = self.fs['capacity']['filesystemBytes'] = '268435456'

    def check(self, label, value):
        assert value, label

    def finish(self):
        self.done = True


class ControllerTest(unittest.TestCase):
    def run_controller(self, finish):
        g = FakeGate()
        report = {'newBootId': 'new', 'hostBefore': {'errors': {}}, 'retainedVolume': {'id': 'one', 'fileSHA256': 'digest', 'inode': '13:2'}}
        saved = {'registryBeforeReboot': g.registry, 'tasksBeforeReboot': 'tasks', 'fstabBeforeReboot': 'config',
                 'diskBeforeReboot': {'identity': {'key': 'old'}}, 'stalePlan': {'idempotencyKey': 'key'}}
        with patch.object(gate, 'host', return_value={'errors': {}}):
            finish(g, report, saved)
        self.assertTrue(g.done)
        self.assertEqual(g.calls, ['grow-system-volume', 'unmount-system-volume', 'delete-system-volume'])

    def test_continuation_keeps_all_operation_helpers_in_scope(self):
        self.run_controller(gate.finish_boot)

    def test_original_missing_scope_bug_is_detected(self):
        source = SCRIPT.read_text()
        start = source.index('    def operation(label, draft):', source.index('def finish_boot('))
        end = source.index('    registry_path', start)
        namespace = {'__file__': str(SCRIPT)}
        exec(compile(source[:start] + source[end:], str(SCRIPT), 'exec'), namespace)
        namespace['host'] = lambda: {'errors': {}}
        with self.assertRaisesRegex(NameError, 'operation'):
            self.run_controller(namespace['finish_boot'])


if __name__ == '__main__':
    unittest.main()
