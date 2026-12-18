// Design-only, in-memory responses for the original six home widgets/forms.
// Passwords/tokens stay in volatile fixture state, never diagnostic metadata.
import {previewSharingShares,previewSharingStatus,previewSharingUsers} from './sharingPreviewFixture'
const clone=<T>(value:T):T=>JSON.parse(JSON.stringify(value))
let previous='',state:Record<string,any>={},users:any[]=[],shares:any[]=[],installed=new Set<string>(),started=Date.now()
function partition(name:string,total:string,extra:Record<string,any>={}){return {name,path:'/dev/'+name,uuid:'DEMO-FS-'+name,filesystem:'ext4',total,...extra}}
function disk(name:string,extra:Record<string,any>={}){return {name,path:'/dev/'+name,size:'32 GiB',total:'32 GiB',used:'12 GiB',usage:38,venderModel:'Preview disk',serial:'PREVIEW-'+name.toUpperCase(),temperature:35,childrens:[partition(name+'1','32 GiB',{mountPoint:'/mnt/'+name+'1',used:'12 GiB',usage:38})],...extra}}
function approvedStorageDisks(){return [
  disk('sda',{size:'128 GiB',total:'128 GiB',used:undefined,usage:undefined,venderModel:'系统 SSD',serial:'DEMO-SYS-001',temperature:34,isSystemRoot:true,isDockerRoot:true,childrens:[partition('sda-gap','0.2 MiB',{filesystem:''}),partition('sda1','128 MiB',{filesystem:'system',protected:true,isSystemRoot:true}),partition('sda2','256 MiB',{filesystem:'system',protected:true,isSystemRoot:true}),partition('sda3','2 GiB',{filesystem:'ext4',mountPoint:'/overlay',protected:true,isSystemRoot:true}),partition('sda-tail','3.7 MiB',{filesystem:''}),partition('sda-free','125.625 GiB',{filesystem:'',protected:true})]}),
  disk('sdb',{size:'128 GiB',total:'128 GiB',used:'12 GiB',usage:38,venderModel:'应用 SSD',serial:'DEMO-APP-002',temperature:38,childrens:[partition('sdb1','32 GiB',{mountPoint:'/mnt/photos',used:'12 GiB',usage:38,available:'18.4 GiB'}),partition('sdb2','64 GiB',{filesystem:'lvm2_member',owner:'LightHost'}),partition('sdb-free','32 GiB',{filesystem:''})]}),
  disk('sdc',{size:'256 GiB',total:'256 GiB',used:undefined,usage:undefined,venderModel:'数据 SSD',serial:'DEMO-DATA-003',temperature:35,childrens:[partition('sdc1','96 GiB',{used:'24 GiB',usage:25}),partition('sdc2','64 GiB',{filesystem:'lvm2_member',owner:'系统'}),partition('sdc-free','96 GiB',{filesystem:''})]}),
  disk('sdd',{size:'1024 GiB',total:'1024 GiB',used:undefined,usage:undefined,venderModel:'NAS 硬盘',serial:'DEMO-NAS-004',temperature:32,childrens:[]}),
  disk('sde',{size:'1024 GiB',total:'1024 GiB',used:undefined,usage:undefined,venderModel:'NAS 硬盘',serial:'DEMO-NAS-005',temperature:33,childrens:[]}),
  disk('sdf',{size:'1024 GiB',total:'1024 GiB',used:undefined,usage:undefined,venderModel:'备用硬盘',serial:'DEMO-NAS-006',temperature:34,childrens:[]}),
]}
export function previewWizardDisks(scenario:string){
 if(previous!==scenario)reset(scenario)
 return clone([...(state['/nas/disk/status/']?.disks||[]),...(state['/raid/list/']?.disks||[])])
}
function reset(scenario:string){
 previous=scenario;started=Date.now();installed=new Set()
 users=previewSharingUsers.map(user=>({userName:user.name,comment:user.comment}))
 shares=previewSharingShares.map(share=>({name:share.name,path:share.path,samba:share.samba,webdav:share.webdav,users:Object.entries(share.permissions).filter(([,permission])=>permission!=='none').map(([userName,permission])=>({userName,ro:permission==='ro',rw:permission==='rw'}))}))
 state={
  '/nas/disk/status/':{disks:approvedStorageDisks()},
  '/raid/list/':{disks:[]},
  '/u/nas/service/status/':previewSharingStatus(),
  '/share/runtime/':{enabled:true,samba:true,webdav:true},
  '/guide/docker/status/':{status:'running',path:'/mnt/photos/docker',errorInfo:''},
  '/guide/download-service/status/':Object.fromEntries(['aria2','qbittorrent','transmission'].map(name=>[name,{status:'stopped',rpcToken:'',rpcPort:6800,webPath:'',configPath:'/mnt/photos/'+name,downloadPath:'/mnt/photos/downloads'}])),
  '/u/guide/ddns/':{ipv4Domain:'Stopped',ipv6Domain:'Stopped',ddnstoDomain:'https://demo.example.invalid:443'},
  '/guide/download/partition/list/':{partitionList:['/mnt/photos']},
  '/guide/docker/partition/list/':{partitionList:['/mnt/photos']},
  '/guide/ddnsto/config/':{token:'',address:'',netAddr:'192.0.2.50',deviceId:'preview-router'},
 }
 if(scenario==='business-all'||scenario==='business-write-error'||scenario==='business-http-error'||scenario==='business-migration-warning'){
  state['/u/nas/service/status/']={linkease:{enabel:true,port:8897},sambas:[{shareName:'photos',path:'/mnt/sdb1/photos'},{shareName:'media',path:'/mnt/sdc1/media'}],webdav:{enable:false,path:'/mnt/sdd1/public',port:8080}}
  for(const name of ['aria2','qbittorrent','transmission'])Object.assign(state['/guide/download-service/status/'][name],{status:'running',webPath:name==='aria2'?'/aria2':name==='qbittorrent'?':8081':':9091',rpcToken:name==='aria2'?'preview-token':''})
  state['/u/guide/ddns/']={ddnstoDomain:'https://demo.example.invalid',ipv4Domain:'v4.example.invalid',ipv6Domain:'https://v6.example.invalid'}
 }
 if(['business-disks','disk-safety','disk-write-error','disk-result-unknown'].includes(scenario)){
  state['/nas/disk/status/'].disks=[
   disk('sda',{isSystemRoot:true,isDockerRoot:true,usage:95,childrens:[{path:'/dev/sda1',name:'sda1',filesystem:'ext4',mountPoint:'/',isSystemRoot:true,total:'32 GiB',used:'30 GiB',usage:95}]}),
   disk('new',{childrens:[]}),
   disk('unmounted',{childrens:[{path:'/dev/unmounted1',name:'unmounted1',uuid:'preview-unmounted',filesystem:'ext4',total:'32 GiB'}]}),
   disk('readonly',{childrens:[{path:'/dev/readonly1',name:'readonly1',filesystem:'ext4',mountPoint:'/mnt/readonly1',isReadOnly:true,total:'32 GiB',used:'12 GiB',usage:38}]}),
   disk('managed',{childrens:[{path:'/dev/managed1',name:'managed1',filesystem:'ext4',mountPoint:'/mnt/docker',owner:'Docker',total:'32 GiB',used:'12 GiB',usage:38}]}),
   disk('portable',{childrens:[{path:'/dev/portable1',name:'portable1',filesystem:'ntfs',total:'32 GiB'}]}),
   disk('swap',{childrens:[{path:'/dev/swap1',name:'swap1',filesystem:'swap',total:'32 GiB'}]}),
   disk('unknown',{size:'',total:'',used:'',usage:undefined,readState:'unknown',childrens:[]}),
   disk('offline',{connected:false,errorInfo:'硬盘未连接，无法读取当前分区状态。',childrens:[]}),
  ]
  state['/raid/list/'].disks=[disk('md0',{venderModel:'RAID1 Preview'})]
 }
 if(scenario==='many-disks')state['/nas/disk/status/'].disks=Array.from({length:24},(_,i)=>disk('disk-'+(i+1),{isSystemRoot:i===0}))
 if(scenario==='business-empty'){state['/nas/disk/status/'].disks=[];state['/raid/list/'].disks=[]}
 if(scenario==='many-shares')state['/u/nas/service/status/'].sambas=Array.from({length:24},(_,i)=>({shareName:'preview-share-'+(i+1),path:'/mnt/sdb1/share-'+(i+1)}))
 if(scenario==='business-missing'){state['/u/nas/service/status/']={linkease:{enabel:false},sambas:[],webdav:{enable:true}};state['/guide/docker/status/']={status:'not installed'};state['/u/guide/ddns/']={ddnstoDomain:'',ipv4Domain:'Disabled',ipv6Domain:'Stopped'}}
 if(scenario==='business-ipv6')state['/u/guide/ddns/']={ddnstoDomain:'',ipv6Domain:'v6.example.invalid'}
 if(scenario==='business-stopped')state['/guide/docker/status/']={status:'stopped'}
 if(scenario==='business-docker-error')state['/guide/docker/status/'].errorInfo='Preview Docker root directory unavailable'
 if(['sharing-empty','business-missing'].includes(scenario)){users=[];shares=[];state['/u/nas/service/status/']={linkease:{enabel:false},sambas:[],webdav:{port:8888}}}
 if(scenario==='sharing-single'){
  users=users.slice(0,1);shares=shares.slice(0,1)
  state['/u/nas/service/status/']={linkease:{enabel:false},sambas:state['/u/nas/service/status/'].sambas.slice(0,1),webdav:{...state['/u/nas/service/status/'].webdav}}
 }
}
const writes=['/app/install/','/guide/docker/switch/','/guide/docker/transfer/','/guide/aria2/init/','/guide/qbittorrent/init/','/guide/transmission/init/','/u/guide/ddns/','/guide/ddnsto/','/guide/ddnsto/address/','/u/nas/linkease/enable','/share/user/create/','/share/user/update/','/share/user/delete/','/share/service/create/','/share/service/update/','/share/service/delete/','/share/quick-setup/','/share/runtime/','/nas/disk/init/','/nas/disk/initrest/','/nas/disk/partition/format','/nas/disk/partition/mount']
const affected:Record<string,string>={'/guide/docker/switch/':'docker','/guide/docker/transfer/':'docker','/u/guide/ddns/':'remote','/guide/ddnsto/':'remote','/guide/ddnsto/address/':'remote','/u/nas/linkease/enable':'sharing','/share/service/create/':'sharing','/share/service/update/':'sharing'}
export function businessFixture(key:string,method:string,body:Record<string,any>,scenario:string,recovered:boolean){
 if(previous!==scenario)reset(scenario)
 const result=(value:unknown)=>({status:200,data:{success:0,result:clone(value),previewOnly:true}})
 if(method==='GET'){
  if(!recovered&&((scenario==='storage-error'&&key==='/nas/disk/status/')||(scenario==='business-raid-error'&&key==='/raid/list/')||(scenario==='services-error'&&['/u/nas/service/status/','/guide/docker/status/','/guide/download-service/status/','/u/guide/ddns/'].includes(key))))return {status:503,data:{error:'Synthetic business read failure',previewOnly:true}}
  if(key==='/system/status/')return result(scenario==='system-missing'?{}:{cpuUsage:scenario==='system-zero'?0:scenario==='system-high'?96:1,cpuTemperature:scenario==='system-zero'?0:scenario==='system-high'?116:48,memAvailablePercentage:scenario==='system-zero'?0:scenario==='system-high'?4:73,memTotal:'4 GiB',memAvailable:'3 GiB',uptime:109000+Math.floor((Date.now()-started)/1000),localtime:'2026-10-16 12:52:59'})
  if(key==='/share/user/list/')return result({users})
  if(key==='/share/service/list/')return result({services:shares})
  if(key in state)return result(state[key])
 }
 if(method!=='POST')return
 if(key==='/app/check/')return result({status:body.checkRunning?'running':scenario==='business-install'&&!installed.has(body.name)?'uninstalled':'installed'})
 if(key==='/network/checkPublicNet/')return result(scenario==='business-public-warning'?{}:{address:body.ipVersion==='ipv6'?'2001:db8::50':'192.0.2.50'})
 if(!writes.includes(key))return
 if(scenario==='business-write-error')return {status:200,data:{success:1,error:'Synthetic write rejected; no settings changed',previewOnly:true}}
 if(scenario==='business-http-error')return {status:503,data:{error:'Synthetic HTTP write failure; no settings changed',previewOnly:true}}
 if(key==='/app/install/'){installed.add(body.name);if(body.name==='app-meta-linkease'){installed.add('luci-app-linkease');installed.add('linkease')}if(body.name==='app-meta-ddnsto')installed.add('ddnsto')}
 if(key==='/guide/docker/switch/')state['/guide/docker/status/'].status=body.enable?'running':'stopped'
 if(key==='/guide/docker/transfer/'){
  if(scenario==='business-migration-warning'&&!body.force)return result({emptyPathWarning:true})
  if(!body.path)return {status:400,data:{error:'Missing migration path'}}
  state['/guide/docker/status/'].path=body.path
 }
 const download=key.match(/^\/guide\/(aria2|qbittorrent|transmission)\/init\/$/)
 if(download){if(!body.configPath||!body.downloadPath)return {status:400,data:{error:'Missing download path'}};Object.assign(state['/guide/download-service/status/'][download[1]],body,{status:'running'})}
 if(key==='/u/guide/ddns/')state[key][body.ipVersion==='ipv6'?'ipv6Domain':'ipv4Domain']=body.domain
 if(key==='/guide/ddnsto/')state['/u/guide/ddns/'].ddnstoDomain='https://preview-ddnsto.example.invalid'
 if(key==='/u/nas/linkease/enable')state['/u/nas/service/status/'].linkease={enabel:true,port:8897}
 if(key==='/share/user/create/'||key==='/share/user/update/'){users=users.filter(u=>u.userName!==body.userName);users.push({...body})}
 if(key==='/share/user/delete/'){users=users.filter(u=>u.userName!==body.userName);for(const share of shares)share.users=(share.users||[]).filter((u:any)=>u.userName!==body.userName)}
 if(key==='/share/service/create/'||key==='/share/service/update/'){shares=shares.filter(s=>s.name!==(body.originalName||body.name));shares.push({...body,originalName:undefined})}
 if(key==='/share/service/delete/')shares=shares.filter(s=>s.name!==body.name)
 if(key==='/share/quick-setup/'){
  if(!users.some(user=>user.userName===body.userName))users.push({userName:body.userName,comment:body.comment||''})
  const existing=shares.find(share=>share.name===body.name),permissions=(existing?.users||[]).filter((user:any)=>user.userName!==body.userName)
  shares=shares.filter(share=>share.name!==body.name);shares.push({name:body.name,path:body.path,samba:Boolean(body.samba||existing?.samba),webdav:Boolean(body.webdav||existing?.webdav),users:[...permissions,{userName:body.userName,ro:body.permission==='ro',rw:body.permission==='rw'}]})
 }
 if(key==='/share/runtime/')state[key]={enabled:Boolean(body.enabled),samba:Boolean(body.samba),webdav:Boolean(body.webdav)}
 if(key.startsWith('/share/')){state['/u/nas/service/status/'].sambas=shares.filter(s=>s.samba).map(s=>({shareName:s.name,path:s.path}));state['/u/nas/service/status/'].webdav={path:shares.find(s=>s.webdav)?.path,port:8888}}
 let diskResult:unknown
 if(key.startsWith('/nas/disk/')){
  const disks=state['/nas/disk/status/'].disks
  const match=disks.find((d:any)=>d.path===body.path||d.childrens?.some((p:any)=>p.path===body.path))
  if(match){if(key==='/nas/disk/init/')match.childrens=[{name:match.name+'1',path:match.path+'1',filesystem:'ext4',mountPoint:'/mnt/'+match.name+'1'}];else{const partition=match.childrens?.find((p:any)=>p.path===body.path)||match.childrens?.[0];if(partition){Object.assign(partition,{mountPoint:body.mountPoint||'/mnt/'+partition.name,filesystem:'ext4',isReadOnly:false});diskResult=partition}}if(!diskResult)diskResult=match}
 }
 const changed=affected[key]|| (key.startsWith('/nas/disk/')?'disks':undefined)
 if(changed)window.setTimeout(()=>window.dispatchEvent(new CustomEvent('quickstart-business-refresh',{detail:[changed]})),0)
 return result(diskResult||(key==='/u/nas/linkease/enable'?{port:'8897'}:{}))
}
