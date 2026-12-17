DEPENDENCY='PACKAGE_libunbound_dnstap:protobuf-c/host'
PATCH_SHA256='11141d2a753213313eea00cf8d9d019a66f296152929ad3428b58432983524ab'
from pathlib import Path
import hashlib,json,os,subprocess,tempfile
sdk=Path('/builders/projects/openwrt-sdk-builder/state/sdk/ipk/openwrt-sdk-24.10.1-x86-64_gcc-13.3.0_musl.Linux-x86_64')
parser=sdk/'scripts/package-metadata.pl'
names=['unbound','protobuf-c','protobuf']
paths=[sdk/'tmp/info'/('.packageinfo-feeds_packages_'+n) for n in names]
original=[p.read_text() for p in paths]
assert 'Build-Depends:' not in original[0]
assert 'Build-Depends/host: protobuf/host' in original[1]
inputs=[parser,sdk/'scripts/metadata.pm',sdk/'include/package-dumpinfo.mk',sdk/'rules.mk',*paths]
def digest(p):return hashlib.sha256(p.read_bytes()).hexdigest()
before={str(p.relative_to(sdk)):digest(p) for p in inputs}
with tempfile.TemporaryDirectory(prefix='qs-e3-extra3-hostgraph-') as tmp:
 root=Path(tmp)
 probe=root/'probe.mk'
 probe.write_text("show:\n\t@printf '%s\\n' '$(package/feeds/packages/unbound/compile)' '$(package/feeds/packages/protobuf-c/host/compile)' 'CONFIG=$(CONFIG_PACKAGE_libunbound_dnstap)' \n")
 def graph(patched,enabled):
  first=original[0]
  if patched:first=first.replace('\n','\nBuild-Depends: '+DEPENDENCY+'\n',1)
  info=root/'packageinfo';info.write_text(first+'\n'+original[1]+'\n'+original[2])
  result=subprocess.run(['perl',str(parser),'mk',str(info)],cwd=root,text=True,capture_output=True,timeout=10)
  assert result.returncode==0,result.stderr
  assert "build dependency on 'protobuf" not in result.stderr
  (root/'generated.mk').write_text(result.stdout)
  result=subprocess.run(['make','-s','--no-print-directory','-f',str(root/'generated.mk'),'-f',str(probe),'show','curdir=package','CONFIG_PACKAGE_libunbound_dnstap='+('y' if enabled else '')],cwd=root,text=True,capture_output=True,timeout=10)
  assert result.returncode==0,result.stderr
  return [line.split() for line in result.stdout.splitlines()[:2]]
 red=graph(False,True);on=graph(True,True);off=graph(True,False);baseline_off=graph(False,False)
 host='package/feeds/packages/protobuf-c/host/compile'
 assert host not in red[0],red
 assert set(on[0])-set(red[0])=={host} and set(red[0])<=set(on[0]),on
 assert host not in off[0] and set(off[0])==set(baseline_off[0]),off
 assert 'package/feeds/packages/protobuf/host/compile' in on[1],on
 assert before=={str(p.relative_to(sdk)):digest(p) for p in inputs}
 print(json.dumps({'status':'passed-real-SDK-metadata-conditional-host-graph-only','baselineEnabled':red,'baselineDisabled':baseline_off,'candidateEnabled':on,'candidateDisabled':off,'candidatePatchSHA256':PATCH_SHA256,'SDKInputSHA256':before,'checks':4,'SDKInputsUnchanged':True,'packageCompilations':0,'newSDKBuilds':0,'actualConfigureAfterFixVerified':False,'fourPackagesQualified':False},indent=2))
