import {decodeDockerStatus,type DockerDraft,type DockerPreview,type DockerMode} from '../storage/dockerClient'
import type {StorageResource,StorageSnapshot} from '../storage/types'
import owners from './storageOwnerReadOnlyFixture.json'

// Home-page product scenario: two prepared, mounted data partitions. The
// captured storage inventory remains untouched on /storage and ?review=current.
const targets = [
  {device:'sdb',size:32,mount:'/mnt/vio2-1',uuid:'a3c00642-07e2-4e96-8385-1f52e6000001'},
  {device:'sdd',size:24,mount:'/mnt/vio4-1',uuid:'a3c00642-07e2-4e96-8385-1f52e6000002'},
] as const

export function addDockerMigrationTargets(snapshot:StorageSnapshot,at:string):void {
  const resources:StorageResource[]=[]
  for(const target of targets){
    const bytes=String(target.size*1024**3),diskId=`disk:design-docker-${target.device}`,partId=`partition:design-docker-${target.device}`,fsId=`filesystem:design-docker-${target.device}`
    const capacity={blockBytes:bytes,filesystemBytes:null,usedBytes:null,availableBytes:null,metadataUsedPercent:null,dataUsedPercent:null,vgFreeBytes:null,source:'design-scenario',sampledAt:at}
    const common={owner:'system',revision:'design-docker-target-v1',readState:'fresh' as const,extent:null,operations:[],protected:false,readOnly:false}
    const mount={id:`mount:${target.mount}`,purpose:`挂载于 ${target.mount}`}
    resources.push({id:diskId,kind:'disk',name:target.device,parents:[],currentPath:`/dev/${target.device}`,identity:{key:`design-disk:${target.device}`,reliable:true},capacity:{...capacity},consumers:[],mounts:[],...common})
    resources.push({id:partId,kind:'partition',name:`${target.device}1`,parents:[diskId],currentPath:`/dev/${target.device}1`,identity:{key:`design-disk:${target.device}:part1`,reliable:true,uuid:`${target.uuid.slice(0,-1)}${target.device==='sdb'?'3':'4'}`},capacity:{...capacity},consumers:[mount],mounts:[target.mount],...common})
    resources.push({id:fsId,kind:'filesystem',name:'ext4',parents:[partId],currentPath:`/dev/${target.device}1`,identity:{key:`design-disk:${target.device}:part1`,reliable:true,uuid:target.uuid},capacity:{...capacity,filesystemBytes:bytes,usedBytes:String(2*1024**3),availableBytes:String((target.size-3)*1024**3)},consumers:[mount],mounts:[target.mount],filesystem:'ext4',...common})
  }
  snapshot.resources.push(...resources)
  snapshot.topologyRevision+=':docker-design-targets'
}

// A preview can be inspected in the design page, but apply is never mocked as
// success: the independent design server must not claim to migrate Docker.
export function dockerMigrationPreview(body:unknown):{status:number;data:unknown}{
  const draft=body as DockerDraft
  const target=targets.find(t=>`filesystem:design-docker-${t.device}`===draft?.resourceId)
  if(draft?.kind!=='migrate'||!target||draft.mountPoint!==target.mount||!draft.path?.startsWith(target.mount+'/')||draft.path.split('/').some(part=>part==='.'||part==='..'))return {status:400,data:{success:-1,error:'请选择演示数据盘上的目标目录'}}
  const docker=decodeDockerStatus(owners.docker),source=docker.handoff?.parameters.target
  if(!source||docker.runtime?.path!==source.path)return {status:409,data:{success:-1,error:'演示来源状态不可用'}}
  const binding={resourceId:draft.resourceId!,identity:`design-disk:${target.device}:part1`,uuid:target.uuid,ancestry:[],mountPoint:target.mount,mountRoot:'/',path:draft.path,filesystemBytes:String(target.size*1024**3),inode:'1'}
  // The second disk models an existing Docker root so all three choices can
  // be reviewed in the same UI without pretending that a design apply ran.
  const mode:DockerMode=draft.mode||'copy',targetContents=target.device==='sdd'&&draft.path===target.mount+'/docker'?'docker':'empty'
  if(!['copy','switch','replace'].includes(mode))return {status:400,data:{success:-1,error:'不支持的 Docker 操作'}}
  if(mode==='copy'&&targetContents==='docker')return {status:409,data:{success:-1,error:'APP_VOLUME_TARGET_NOT_EMPTY: 目标已有数据'}}
  if(mode==='replace'&&targetContents==='empty')return {status:409,data:{success:-1,error:'DOCKER_TARGET_EMPTY: 空目标请直接迁移当前数据'}}
  const backupPath=mode==='replace'?target.mount+'/.quickstart-docker-backup-0123456789abcdef0123456789abcdef':undefined
  const requiredBytes=mode==='switch'?String(16*1024**2):String(Math.ceil(Number(docker.runtime.bytes)*1.2))
  const steps=mode==='switch'?['核对已有 Docker 数据','停止 Docker','切换目录并核对启动']:mode==='replace'?['保留目标旧数据','暂停 Docker 并复制当前数据','切换目录并核对启动']:['核对目标磁盘','暂停 Docker 并复制数据','切换目录并核对启动']
  const preview:DockerPreview={source,target:binding,mode,targetContents,backupPath,requiredBytes,availableBytes:String((target.size-3)*1024**3),steps,confirmation:binding.path,plan:{signature:'design-preview-only',expiresAt:new Date(Date.now()+10*60*1000).toISOString(),request:{action:'docker-migrate',targets:[{id:binding.resourceId,mode:'use'}],parameters:{kind:'migrate',mode,source,target:binding,targetContents,backupPath,requiredBytes}}}}
  return {status:200,data:{success:0,result:preview}}
}
