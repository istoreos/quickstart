import{capacityLabel,type StorageResource}from'./types'
import{deviceName,diskRegions,filesystemFor}from'./diskLayout'

// Adapt real ordinary block/FS facts to the original DiskItem view. Unknown
// filesystem usage stays unknown; array/pool metrics are never borrowed.
export function legacyHomeDisk(disk:StorageResource,resources:StorageResource[]){
 const parts=diskRegions(disk,resources),files=parts.map(p=>filesystemFor(p,resources)).filter((f):f is StorageResource=>!!f),mounted=files.filter(f=>f.mounts.length)
 const known=mounted.length>0&&mounted.every(f=>f.capacity.usedBytes!==null&&f.capacity.filesystemBytes!==null&&BigInt(f.capacity.filesystemBytes)>0n)
 const used=known?mounted.reduce((n,f)=>n+BigInt(f.capacity.usedBytes!),0n):undefined,total=known?mounted.reduce((n,f)=>n+BigInt(f.capacity.filesystemBytes!),0n):undefined
 const children:MountPoint[]=(parts.every(p=>p.kind==='unallocated-range')?[]:parts).filter(p=>p.id!==disk.id||!!disk.filesystem).map(p=>{const f=filesystemFor(p,resources);return{name:deviceName(p),path:p.currentPath,uuid:f?.identity.uuid,filesystem:p.kind==='unallocated-range'?'Free Space':f?.filesystem||p.filesystem||'No FileSystem',mountPoint:p.mounts[0],sizeInt:p.capacity.blockBytes||'0',total:capacityLabel(f?.capacity.filesystemBytes||p.capacity.blockBytes),used:capacityLabel(f?.capacity.usedBytes),isSystemRoot:p.protected,isReadOnly:p.readOnly}})
 const model:NasDiskModel={name:deviceName(disk),path:disk.currentPath,size:capacityLabel(disk.capacity.blockBytes),venderModel:disk.protected?undefined:disk.model,isSystemRoot:disk.protected,usage:used!==undefined&&total?Math.round(Number(used*100n/total)):undefined,used:used!==undefined?capacityLabel(String(used)):undefined,childrens:children,smartWarning:disk.details?.health==='failed',errorInfo:disk.readState!=='fresh'?'信息待核实':undefined,isDockerRoot:disk.consumers.some(c=>c.id.startsWith('app:docker:'))}
 const native=!!model.errorInfo||known||!disk.filesystem&&(parts.every(p=>p.kind==='unallocated-range')||!disk.partitionTable&&!children.length)||!disk.protected&&!!files.length&&!mounted.length
 return{resource:disk,model,native,name:deviceName(disk)+'【'+capacityLabel(disk.capacity.blockBytes)+'】'+(!disk.protected&&disk.model?'('+disk.model+')':''),state:mounted.length?'用量待读取':disk.protected?'系统存储 · 用量待读取':files.length?'未挂载':'已有存储布局'}
}
