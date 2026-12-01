import type {SettingsKind} from '../backend/capabilities'
export type Draft=Record<string,string|boolean>
export const settingsKinds:SettingsKind[]=['wan','pppoe','lan','dns','wifi','wifi_enable','dhcp','lease','finish_guide']
export function settingsDraft(kind:SettingsKind,s:any):Draft {
  const lan=s?.lan||{},wan=s?.wan||{},wifi=s?.wireless?.ifaces?.[0]||{},dns=s?.dns||{}
  return {proto:wan.wanProto==='static'?'static':'dhcp',ip:kind==='wan'?wan.staticIp||'':kind==='lease'?'':lan.lanIp||'',mask:kind==='wan'?wan.subnetMask||'255.255.255.0':lan.netMask||'255.255.255.0',gateway:wan.gateway||'',dns_mode:wan.dnsProto||'auto',dns:Array.isArray(wan.manualDnsIp)?wan.manualDnsIp.join(', '):'',enable_lan_dhcp:false,account:s?.pppoe?.account||'',password:'',enable_dhcp:false,start:lan.dhcpStart||'',end:lan.dhcpEnd||'',interface:dns.interfaceName||'wan',mode:dns.dnsProto||'auto',servers:Array.isArray(dns.manualDnsIp)?dns.manualDnsIp.join(', '):'',iface:wifi.ifaceName||'',ssid:wifi.ssid||'',key:'',encryption:wifi.encryption||'psk2',hidden:!!wifi.hidden,enable:!wifi.disabled,enabled:!!lan.enableDhcp,lease_time:lan.leaseTime||'12h',action:'add',mac:'',hostname:'',bind:true}
}
export function settingsAction(kind:SettingsKind,draft:Draft):Record<string,unknown> {
  if(!settingsKinds.includes(kind))throw Error('unsupported')
  const fields:Record<SettingsKind,string[]>={wan:['proto','ip','mask','gateway','dns_mode','dns','enable_lan_dhcp'],pppoe:['account','password','enable_lan_dhcp'],lan:['ip','mask','enable_dhcp','start','end'],dns:['interface','mode','servers'],wifi:['iface','ssid','key','encryption','hidden'],wifi_enable:['iface','enable'],dhcp:['enabled','start','end','lease_time'],lease:['action','mac','ip','hostname','bind'],finish_guide:[]}
  const value:Record<string,unknown>={kind}
  for(const key of fields[kind]){const item=draft[key];if(typeof item==='string'&&(item.length>256||/[\x00-\x1f\x7f]/.test(item)))throw Error('invalid');value[key]=key==='dns'||key==='servers'?String(item).split(/[,\s]+/).filter(Boolean):item}
  if(kind==='wifi'&&(!value.ssid||new TextEncoder().encode(String(value.ssid)).length>32||value.encryption!=='none'&&(new TextEncoder().encode(String(value.key)).length<8||new TextEncoder().encode(String(value.key)).length>63)))throw Error('invalid')
  if(kind==='pppoe'&&(!value.account||!value.password))throw Error('invalid')
  if((value.dns as any[])?.length>4||(value.servers as any[])?.length>4)throw Error('invalid')
  return value
}
export function reconnectURL(ip:unknown,current:Location):string|undefined {
  if(typeof ip!=='string'||!/^([0-9]{1,3}\.){3}[0-9]{1,3}$/.test(ip)||ip.split('.').some(x=>Number(x)>255))return
  const parts=ip.split('.').map(Number);if(parts[0]===0||parts[0]===127||parts[0]>=224||parts[3]===0||parts[3]===255)return
  const url=new URL(current.href);url.hostname=ip;url.search='';url.hash='';url.username='';url.password='';return url.href
}
