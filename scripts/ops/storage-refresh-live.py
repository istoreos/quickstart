"""Create a temporary lab UI session and always destroy it; never print credentials."""
import json
import os
from pathlib import Path
import secrets
import shlex
import subprocess


def session(method, data):
    raw = subprocess.check_output([
        'ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=8', 'root@192.168.30.7',
        'ubus -S call session ' + method + ' ' + shlex.quote(json.dumps(data)),
    ], text=True, timeout=20)
    return json.loads(raw or '{}')


sid = session('create', {'timeout': 600})['ubus_rpc_session']
try:
    session('set', {'ubus_rpc_session': sid, 'values': {'username': 'root', 'token': secrets.token_hex(24)}})
    for scope, objects in [('ubus', [['*', '*']]), ('access-group', [['*', 'read']]), ('uci', [['*', 'read']])]:
        session('grant', {'ubus_rpc_session': sid, 'scope': scope, 'objects': objects})
    environment = dict(os.environ, QS_REFRESH_SESSION=sid, STORAGE_UX_SESSION=sid)
    script = os.environ.get('QS_REFRESH_SCRIPT', str(Path(__file__).with_suffix('.cjs')))
    subprocess.run(['/config/.local/share/mise/installs/node/24.15.0/bin/node', script], env=environment, check=True)
finally:
    session('destroy', {'ubus_rpc_session': sid})
