// DESIGN ONLY: public storage fields from the 95d93c3 VM snapshot. The home
// Docker scenario adds display targets and a preview; execution is refused.
import snapshot from './storageCurrentReadOnlyFixture.json'
import owners from './storageOwnerReadOnlyFixture.json'
import {decodeSnapshot} from '../storage/types'
import {capabilities as demoCapabilities,type Feature} from './storageCapabilitiesPrototype'
import {addDockerMigrationTargets,dockerMigrationPreview} from './dockerMigrationFixture'
export function storageCurrentReadOnlyFixture(key:string,method:string,body?:unknown){
 const replay=new URLSearchParams(location.search).get('review')==='current'||new URLSearchParams(location.search).get('review')==='implementation'
 const sample=new URLSearchParams(location.search).get('sample')
 const dockerScenario=(location.pathname==='/'||location.pathname.endsWith('/index.html'))&&!replay&&sample!=='empty'
 if(replay&&key.startsWith('/raid/')){
  if(method!=='GET')return {status:403,data:{success:-1,error:'当前实现只读回放，不接受阵列操作'}}
  if(key==='/raid/list/')return {status:200,data:snapshot.legacyRaid}
 }
 if(!key.startsWith('/storage/v1/'))return
 if(key==='/storage/v1/docker/plans/'&&method==='POST'&&dockerScenario)return dockerMigrationPreview(body)
 if(method!=='GET')return {status:403,data:{success:-1,error:'当前页面只读回放。请切换交互提案体验内存操作。'}}
 const name=key.slice('/storage/v1/'.length).split('/')[0]
 // Advance only the replay sampling clock, so the production freshness timer
 // does not misrepresent this historical replay as a failed current read.
 const inventory=decodeSnapshot(structuredClone(snapshot.inventory)),at=new Date().toISOString()
 inventory.sampledAt=at
 for(const source of inventory.sources){source.sampledAt=at;if(source.readState==='fresh')source.lastSuccessfulAt=at}
 for(const resource of inventory.resources)resource.capacity.sampledAt=at
 if(dockerScenario)addDockerMigrationTargets(inventory,at)
 // Explicit design scenarios change displayed qualification only; all writes remain refused.
 const profile=new URLSearchParams(location.search).get('capability')
 if(profile&&profile!=='ready'){
  inventory.capabilityRevision+=':'+profile
  for(const c of inventory.capabilities){const sample=demoCapabilities.features[c.feature as Feature];if(sample&&sample.state!=='ready'){c.state=sample.state;c.message=sample.reason;c.nextAction=sample.next}}
  if(['unknown','checking','error','forbidden'].includes(profile))for(const c of inventory.capabilities){c.state=profile;c.message=demoCapabilities.features.mount.reason}
  for(const r of inventory.resources)for(const op of r.operations){const key=op.name.includes('-system-')?'lvm':op.name==='format'||op.name==='prepare'||op.name==='create-range'?'ext4':op.name==='mount'||op.name==='unmount'?'mount':op.name==='delete'?'partition':'';const blocked=inventory.capabilities.find(c=>c.feature===key&&c.state!=='ready');if(blocked||['unknown','checking','error','forbidden'].includes(profile)){op.allowed=false;op.reasons=[{code:'DESIGN_CAPABILITY',message:blocked?.message||demoCapabilities.features.mount.reason}]}}
 }
 if(sample==='empty')inventory.resources=[]
 if(sample==='stale'){inventory.readState='stale';for(const source of inventory.sources){source.readState='stale';source.lastError='设计场景：读取失败，保留上次数据。'}for(const resource of inventory.resources)resource.readState='stale'}
 const result=name==='docker'?owners.docker:name==='lighthost'?owners.lighthost:name==='inventory'?inventory:name==='attention'?snapshot.attention:name==='tasks'?snapshot.tasks:name==='recovery'?snapshot.recovery:name==='backups'?snapshot.backups:name==='loops'?{items:[],capabilities:{manage:''}}:undefined
 return result===undefined?{status:404,data:{success:-1,error:'该读取未包含在只读回放中'}}:{status:200,data:{success:0,result}}
}
