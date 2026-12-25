import json,os,secrets,shlex,subprocess
from pathlib import Path
def ubus(method,data):
 raw=subprocess.check_output(['ssh','-o','BatchMode=yes','-o','ConnectTimeout=8','root@192.168.30.7','ubus -S call session '+method+' '+shlex.quote(json.dumps(data))],text=True,timeout=20)
 return json.loads(raw or '{}')
sid=ubus('create',{'timeout':300})['ubus_rpc_session']
try:
 ubus('set',{'ubus_rpc_session':sid,'values':{'username':'root','token':secrets.token_hex(24)}})
 for scope,objects in [('ubus',[['*','*']]),('access-group',[['*','read']]),('uci',[['*','read']])]:ubus('grant',{'ubus_rpc_session':sid,'scope':scope,'objects':objects})
 env=dict(os.environ,QS_REFRESH_SESSION=sid,QS_REFRESH_OUT=os.environ.get('QS_REFRESH_OUT','/tmp/qs-storage-refresh-review'))
 subprocess.run(['/config/.local/share/mise/installs/node/24.15.0/bin/node',str(Path(__file__).with_name('reproduce.cjs'))],env=env,check=True)
finally:ubus('destroy',{'ubus_rpc_session':sid})
