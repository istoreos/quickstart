"""Read-only new-boot observation; transport failures never repeat effects."""
import re
import subprocess
import time
from pathlib import Path


def terminal_task_states(v, tasks):
    """Retain the one frozen failed RAID record; reject every unknown failure."""
    allowed = v.get('expectedFailedTaskIDs', [])
    if allowed:
        assert v.get('deploymentKind') == 'manual-payload' and v['round'] == 3 and v['fixtureRevision'] == 3
        assert allowed == ['2c89970e9cfbef6bee9f17c036ab62e44d827805bb1ebea1a61950d1eaedf812']
    states = {t['id']: t['state'] for t in tasks}
    assert states and len(states) == len(tasks)
    assert all(states.get(key) == 'failed' for key in allowed)
    for task in tasks:
        assert task['state'] == ('failed' if task['id'] in allowed else 'succeeded')
        if task['id'] in allowed:
            assert task['plan']['request']['action'] == 'raid/create'
            assert task['steps'][0] == {'name': 'raid/create', 'state': 'failed', 'error': 'RAID_RANGE_CHANGED'}
    return states


def native_fixture(v):
    """Keep maintenance qualification separate from exhausted E1 resources."""
    if v.get('deploymentKind') == 'manual-payload':
        assert v['dmi'] == 'QS-M5-MANUAL-20261205' and v['SDKQualified'] is False
        assert v['round'] in [1, 2, 3] and v['authorization'] == 'user-manual-functional-validation-20261205'
        assert v['memoryMiB'] == 1024 and v['vCPUs'] == 2
        lab = Path(__file__).resolve().parents[2] / 'bin/storage-manual-20261205' / ('vm-r' + str(v['round']))
        assert v['labPath'] == str(lab) and v['sshPort'] == 29072 + (v['round']-1)*100 and v['webPort'] == v['sshPort']+8
        assert [v['batchSerial'], v['uiSerial']] == ['QS-M5-MANUAL-BATCH', 'QS-M5-MANUAL-UI']
        assert (lab / '.qs-manual-owned').read_text() == 'quickstart-manual-acceptance-20261205\n'
        return lab
    if v['dmi'] == 'QS-M5-ROOTMAINT-20261204':
        assert v['round'] in [1, 2, 3]
        assert v['authorization'] == 'original-task-E3-native-maintenance-three-rounds'
        assert v['memoryMiB'] == 1024 and v['vCPUs'] == 2
        family, stamp, port = 'rootmaint', '20261204', 28572
    else:
        assert v['dmi'] == 'QS-M5-ROOTQUAL-20261203'
        assert (v['round'] in [1, 2, 3]
                or v['round'] == 4 and v.get('additionalRoundAuthorization') == 'user-approved-E1-extra1-20261203'
                or v['round'] == 5 and v.get('additionalRoundAuthorization') == 'user-approved-E1-extra2-20261204')
        family, stamp, port = 'rootqual', '20261203', 28072
    lab = Path('/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work') / ('m5-' + family + '-r' + str(v['round']) + '-' + stamp)
    assert v['labPath'] == str(lab)
    assert v['sshPort'] == port + (v['round'] - 1) * 100 and v['webPort'] == v['sshPort'] + 8
    assert [v['batchSerial'], v['uiSerial']] == [('QS-M5-' + family.upper() + '-' + kind)[:20] for kind in ['BATCH', 'UI']]
    assert (lab / ('.qs-' + family + '-owned')).read_text() == 'quickstart-' + family + '-acceptance-' + stamp + '\n'
    return lab


def await_new_boot(remote, before, dmi, *, expected=None, timeout=240):
    deadline = time.monotonic() + timeout
    while True:
        try:
            identity = remote('cat /sys/class/dmi/id/product_serial\ncat /proc/sys/kernel/random/boot_id').splitlines()
        except (RuntimeError, subprocess.TimeoutExpired):
            identity = None
        if identity is not None:
            assert len(identity) == 2 and identity[0] == dmi, 'dedicated guest identity changed'
            boot = identity[1]
            assert re.fullmatch('[a-f0-9-]{36}', boot), 'kernel boot identity unavailable'
            assert not expected or boot == expected, 'continuation must retain the exact observed boot'
            if boot != before:
                return boot
        assert time.monotonic() < deadline, 'new boot not observed; preserve original task without another reboot'
        time.sleep(2)
