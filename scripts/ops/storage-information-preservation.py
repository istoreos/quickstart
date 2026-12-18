"""Hash existing configuration and task bytes; never save configuration contents."""
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile

output = Path(os.environ['QS_INFORMATION_PRESERVATION'])
files = [f'etc/config/{n}' for n in ['network','dhcp','firewall','fstab','mdadm','lighthost','dockerd']]
files += [f'etc/quickstart/storage/{n}.json' for n in ['lighthost','docker','system-volumes']]
files += ['etc/quickstart/storage/tasks']
def ssh(command):
    return subprocess.check_output(['ssh','-o','BatchMode=yes','-o','ConnectTimeout=8','root@192.168.30.7',command],timeout=60)
archive=tarfile.open(fileobj=io.BytesIO(ssh('tar -C / -c '+' '.join(files))))
hashes={m.name:hashlib.sha256(archive.extractfile(m).read()).hexdigest() for m in archive if m.isfile()}
commands={'mdstat':'cat /proc/mdstat','incus':'incus list -c ns --format csv','docker':'docker ps -a --format "{{.Names}} {{.Status}}"','vmFlag':'uci -q get lighthost.@lighthost[0].vm_workflow_enabled','tools':'sha256sum /usr/libexec/quickstart-storage-guard /usr/bin/backuprepo'}
result={'target':'root@192.168.30.7','hashes':hashes,'runtime':{name:ssh(command).decode().strip() for name,command in commands.items()}}
output.parent.mkdir(parents=True,exist_ok=True)
output.write_text(json.dumps(result,ensure_ascii=False,indent=2)+'\n')
print(json.dumps({'saved':str(output),'files':len(hashes),'tasks':sum('/tasks/' in n and n.endswith('.json') for n in hashes)}))
