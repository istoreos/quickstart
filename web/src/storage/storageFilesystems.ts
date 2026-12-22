import type{StorageSnapshot}from'./types'

export type FileFilesystem='ext4'|'btrfs'|'exfat'|'ntfs'
export interface FileFilesystemOption{value:FileFilesystem;label:string;description:string;disabled?:boolean;reason?:string}

export function availableFileFilesystems(capabilities:StorageSnapshot['capabilities'],mounting:boolean):FileFilesystemOption[]{
 const ready=(feature:string)=>capabilities.some(item=>item.feature===feature&&item.state==='ready')
 const ext4Ready=ready('ext4')&&(!mounting||ready('ext4-mount'))
 const result:FileFilesystemOption[]=[{value:'ext4',label:'EXT4（推荐）',description:'适合本机长期存储，默认开启日志',disabled:!ext4Ready,reason:ext4Ready?'':'缺少 EXT4 格式化或挂载能力'}]
 const btrfsReady=ready('format:btrfs')&&(!mounting||ready('mount:btrfs'))
 result.push({value:'btrfs',label:'Btrfs',description:'Linux 基础支持，最低 120 MiB',disabled:!btrfsReady,reason:btrfsReady?'':'缺少 Btrfs 格式化或挂载能力'})
 for(const item of [{value:'exfat' as const,label:'exFAT',description:'适合跨设备交换文件'},{value:'ntfs' as const,label:'NTFS',description:'适合与 Windows 交换文件'}]){
  const format=capabilities.find(c=>c.feature==='format:'+item.value)
  const mount=capabilities.find(c=>c.feature==='mount:'+item.value)
  const editor=capabilities.find(c=>c.feature==='editor-format:'+item.value)
  const reason=format?.state!=='ready'?format?.message||'格式化能力尚未核实':editor?.state!=='ready'?editor?.message||'当前磁盘编辑器尚未开放此格式的安全执行与读回':mounting&&mount?.state!=='ready'?mount?.message||'挂载能力尚未核实':''
  result.push({...item,disabled:!!reason,reason})
 }
 return result
}

export const filesystemLabel=(value:string)=>({ext4:'EXT4',btrfs:'Btrfs',exfat:'exFAT',ntfs:'NTFS'} as Record<string,string>)[(value||'ext4').toLowerCase()]||value.toUpperCase()
export const filesystemUUIDValid=(value:string|undefined,filesystem:FileFilesystem)=>filesystem==='exfat'?/^[A-Fa-f0-9]{4}-[A-Fa-f0-9]{4}$/.test(value||''):filesystem==='ntfs'?/^[A-Fa-f0-9]{16}$/.test(value||''):/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/i.test(value||'')
