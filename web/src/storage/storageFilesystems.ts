import type{StorageSnapshot}from'./types'

export type FileFilesystem='ext4'|'btrfs'
export interface FileFilesystemOption{value:FileFilesystem;label:string;description:string}

export function availableFileFilesystems(capabilities:StorageSnapshot['capabilities'],mounting:boolean):FileFilesystemOption[]{
 const ready=(feature:string)=>capabilities.some(item=>item.feature===feature&&item.state==='ready')
 const result:FileFilesystemOption[]=[{value:'ext4',label:'EXT4（推荐）',description:'兼容系统全部存储能力，默认开启日志'}]
 if(ready('format:btrfs')&&(!mounting||ready('mount:btrfs')))result.push({value:'btrfs',label:'Btrfs',description:'适合 Linux 高级存储，最低 120 MiB'})
 return result
}

export const filesystemLabel=(value:string)=>value==='btrfs'?'Btrfs':'EXT4'
