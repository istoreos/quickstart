import type {StorageResource,StorageSnapshot} from '../storage/types'

type WizardPartition={
  id:string;name:string;path:string;filesystem:string;mountPoint:string;isSystemRoot:boolean;
  isReadOnly:boolean;protected:boolean;owner:string;errorInfo:string
}
type WizardDisk={
  id:string;name:string;path:string;isSystemRoot:boolean;readState:string;errorInfo:string;
  childrens:WizardPartition[]
}

function managedOwner(owner:string){
  // Inventory uses "unknown" when no service has claimed a new partition.
  // Keep it eligible for the disk-preparation handoff; protection is checked separately.
  if(!owner||owner==='system'||owner==='unknown')return ''
  if(owner==='incus')return 'LightHost'
  if(owner==='foreign')return '其他服务'
  return '归属尚未确认'
}

function partition(resource:StorageResource,filesystem?:StorageResource):WizardPartition{
  const file=filesystem||resource
  const fs=file.filesystem||resource.filesystem||''
  const blockMember=/^(lvm2_member|linux_raid_member|crypto_luks|zfs_member)$/i.test(fs)
  return {
    id:resource.id,
    name:resource.name||file.name,
    path:resource.currentPath||file.currentPath,
    filesystem:fs,
    mountPoint:file.mounts[0]||resource.mounts[0]||'',
    isSystemRoot:Boolean(resource.protected||file.protected),
    isReadOnly:Boolean(resource.readOnly||file.readOnly),
    protected:Boolean(resource.protected||file.protected),
    owner:managedOwner(file.owner||resource.owner),
    errorInfo:blockMember?'阵列、存储池或加密成员不能直接共享，请选择已挂载的文件分区':file.readState==='fresh'&&resource.readState==='fresh'?'':'存储状态尚未核实',
  }
}

// Keep the established sharing wizard interaction while consuming the storage
// service's authoritative resource graph. This is a display-only projection;
// writes still go through the storage and sharing APIs with their stable IDs.
export function sharingWizardDisks(snapshot:StorageSnapshot|undefined):WizardDisk[]{
  if(!snapshot)return []
  const resources=snapshot.resources,filesystems=resources.filter(item=>item.kind==='filesystem')
  // Hide physical disks already consumed by an array; the array itself is the
  // shareable storage device. Ignore raw free ranges and whole-disk file systems:
  // creating a normal partition first belongs to Disk Management.
  const arrayMembers=new Set(resources.filter(item=>item.kind==='md').flatMap(item=>item.parents))
  const memberDisks=new Set(resources.filter(item=>arrayMembers.has(item.id)).flatMap(item=>item.parents))
  return resources.filter(item=>(item.kind==='disk'&&item.details?.blockType!=='loop'&&!memberDisks.has(item.id))||item.kind==='md').map(disk=>{
    const direct=resources.filter(item=>item.parents.includes(disk.id)&&item.kind==='partition')
    const rows:WizardPartition[]=[]
    for(const child of direct){
      rows.push(partition(child,filesystems.find(file=>file.parents.includes(child.id))))
    }
    return {
      id:disk.id,name:disk.name,path:disk.currentPath,isSystemRoot:disk.protected,
      readState:snapshot.readState==='fresh'&&disk.readState==='fresh'?'fresh':'unknown',
      errorInfo:snapshot.readState==='fresh'?'':'存储信息尚未确认或已过期',childrens:rows,
    }
  })
}
