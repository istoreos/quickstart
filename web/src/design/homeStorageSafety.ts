// DESIGN ONLY: homepage storage safety decisions kept independent from rendering.
export type PreviewPartition={
  name?:string;path?:string;filesystem?:string;mountPoint?:string;total?:string;used?:string;usage?:number;
  isSystemRoot?:boolean;isReadOnly?:boolean;protected?:boolean;owner?:string;errorInfo?:string
}
export type PreviewDisk={
  name:string;path?:string;size?:string;total?:string;used?:string;usage?:number;isSystemRoot?:boolean;
  connected?:boolean;readState?:string;errorInfo?:string;childrens?:PreviewPartition[]
}

export const filesystem=(part?:PreviewPartition)=>String(part?.filesystem||'').trim().toLowerCase()
export const isUnallocated=(part?:PreviewPartition)=>!part||!filesystem(part)||filesystem(part)==='no filesystem'

export function diskReadIssue(disk?:PreviewDisk){
  if(!disk)return '没有选中的硬盘。'
  if(disk.connected===false)return '硬盘未连接，当前状态无法核实。'
  if(disk.readState==='unknown')return '容量与分区状态尚未核实，暂不提供快捷操作。'
  if(disk.errorInfo)return disk.errorInfo
  return ''
}

export function partitionRestriction(disk:PreviewDisk,part:PreviewPartition|undefined,pending=false){
  if(pending)return '该硬盘已有待执行操作，请先到磁盘管理核对。'
  const readIssue=diskReadIssue(disk);if(readIssue)return readIssue
  if(!part)return ''
  if(part.isSystemRoot||part.protected||disk.isSystemRoot)return '系统或受保护分区不能在首页修改。'
  if(part.owner)return `此分区由 ${part.owner} 管理，请到对应模块调整。`
  if(part.errorInfo)return part.errorInfo
  if(part.isReadOnly)return '分区当前为只读状态，不能执行写入操作。'
  if(filesystem(part)==='swap')return '交换分区不支持作为文件目录挂载。'
  if(!filesystem(part)||filesystem(part)==='no filesystem')return '未识别到可保留的文件系统。'
  return ''
}

export function filesystemWarning(part?:PreviewPartition){
  const fs=filesystem(part)
  if(['ntfs','vfat','fat','fat32','exfat'].includes(fs))return `${fs.toUpperCase()} 可用于普通文件，但不建议承载 Docker 等应用数据。`
  if(fs&&fs!=='ext4'&&fs!=='btrfs'&&fs!=='xfs'&&fs!=='swap')return `${fs.toUpperCase()} 的兼容能力需要在挂载后继续核对。`
  return ''
}

export function mountPathIssue(path:string){
  const value=path.trim()
  if(!value)return '请设置挂载目录。'
  if(value==='/mnt'||!value.startsWith('/mnt/'))return '挂载目录须位于 /mnt 下。'
  if(value.includes('..')||value.includes('//'))return '挂载目录不能包含 .. 或连续斜杠。'
  if(!/^\/mnt\/[A-Za-z0-9._/-]+$/.test(value))return '挂载目录只能包含字母、数字、点、横线、下划线和斜杠。'
  return ''
}
