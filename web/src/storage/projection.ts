import type {StorageSnapshot,StorageResource} from './types'
import {compareDevicesSystemFirst} from './diskLayout'

// MD parents are member partitions. Resolve them to their physical disks for
// the optional member view; never infer membership from /dev names.
export function raidMemberOwners(resources:StorageResource[]):Map<string,StorageResource>{
  const byID=new Map(resources.map(resource=>[resource.id,resource]))
  const owners=new Map<string,StorageResource>()
  for(const array of resources.filter(resource=>resource.kind==='md'))for(const parentID of array.parents){
    let member=byID.get(parentID)
    const seen=new Set<string>()
    while(member&&member.kind!=='disk'&&!seen.has(member.id)){
      seen.add(member.id)
      member=member.parents.map(id=>byID.get(id)).find(Boolean)
    }
    if(member?.kind==='disk')owners.set(member.id,array)
  }
  return owners
}

// Resolve this volume's pool rather than borrowing metrics from a sibling.
export function poolForResource(resource:StorageResource,resources:StorageResource[]):StorageResource|undefined{
  if(resource.kind==='thin-pool')return resource
  const vg=resource.kind==='vg'?resource.identity.uuid:resource.details?.vgUUID
  if(!vg)return undefined
  const candidates=resources.filter(r=>r.kind==='thin-pool'&&r.details?.vgUUID===vg)
  if(resource.kind==='vg')return candidates.length===1?candidates[0]:undefined
  const parents=candidates.filter(r=>resource.parents.includes(r.id))
  if(parents.length)return parents.length===1&&(!resource.details?.pool_lv||resource.details.pool_lv===parents[0].name)?parents[0]:undefined
  const names=candidates.filter(r=>r.name===resource.details?.pool_lv)
  return names.length===1?names[0]:undefined
}

// Shared display projection. The complete snapshot remains the authority for
// details and future preflight; a truncated card is never an operation source.
export function projectStorage(snapshot: StorageSnapshot | null | undefined) {
  const resources = snapshot?.resources || []
  const drives = resources.filter(r => r.kind === 'disk').slice().sort(compareDevicesSystemFirst)
  const physicalDisks = drives.filter(r => r.details?.blockType !== 'loop')
  const arrays = resources.filter(r => r.kind === 'md')
  const memberOwners=raidMemberOwners(resources)
  const manageableDevices=[...physicalDisks.filter(r=>!memberOwners.has(r.id)),...arrays].sort(compareDevicesSystemFirst)
  const physicalIDs = new Set([...drives,...arrays].map(r => r.id))
  const byID = new Map(resources.map(r => [r.id, r]))
  const files = resources.filter(r => r.kind === 'filesystem' && r.filesystem === 'ext4' && !r.protected && r.owner === 'system' && r.parents.some(id => {
    const parent = byID.get(id)
    return physicalIDs.has(id) || parent?.kind === 'partition' && parent.parents.some(p => physicalIDs.has(p))
  }))
  const sourceDisk=(r:StorageResource)=>{const parent=r.parents.map(id=>byID.get(id)).find(Boolean);return parent?.kind==='disk'?parent:parent?.parents.map(id=>byID.get(id)).find(x=>x?.kind==='disk')}
  files.sort((a,b)=>Number(sourceDisk(a)?.details?.blockType==='loop')-Number(sourceDisk(b)?.details?.blockType==='loop')||(a.currentPath||a.name).localeCompare(b.currentPath||b.name,'en',{numeric:true}))
  return {resources, drives, physicalDisks, manageableDevices, memberOwners, files, arrays, pools: resources.filter(r => r.kind === 'thin-pool'), poolResources: resources.filter(r => ['vg', 'thin-pool', 'lv'].includes(r.kind) && !/(^|,)(data|metadata|spare)(,|$)/.test(r.details?.lv_role||''))}
}
