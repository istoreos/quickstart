// DESIGN ONLY: naming-service fixtures, not a second implementation of blockphy.sh.
// The A system disk follows the read-only VM observation: sda4 -> vio2-4.
import type {Drive} from './storageWorkbenchPrototype'
const prefixes:Record<string,string>={
 'DEMO-SYS-001':'vio2','DEMO-SYS-SPARE':'vio2','DEMO-APP-002':'vio3','DEMO-DATA-003':'vio4',
 'DEMO-NEW-01':'vio3','DEMO-SMART-01':'sata1','DEMO-EXT4-01':'sata3',
 'DEMO-USB-7K2P':'usb1_2','DEMO-NVME-0433':'nvme0n1',
 'DEMO-NAS-004':'sata4','DEMO-NAS-005':'sata5','DEMO-NAS-006':'sata6',
 'DEMO-HDD-7K2P':'sata1','DEMO-HDD-9M4Q':'sata2',
}
export type MountNameResult={state:'ready'|'checking'|'error'|'unknown';path:string;reason:string}
export async function previewMountName(disk:Drive,partition:string,sample='ready'):Promise<MountNameResult>{
 await new Promise(resolve=>setTimeout(resolve,250))
 if(sample==='checking')return {state:'checking',path:'',reason:'正在生成挂载目录…'}
 if(sample==='error')return {state:'error',path:'',reason:'未能生成挂载目录，请重试或手动设置。'}
 const prefix=prefixes[disk.serial],number=partition.slice(disk.id.length).replace(/^p/,'')
 if(sample==='unknown'||!prefix||!/^\d+$/.test(number))return {state:'unknown',path:'',reason:'未取得可用的目录建议，可以手动设置。'}
 return {state:'ready',path:'/mnt/'+prefix+'-'+number,reason:''}
}
