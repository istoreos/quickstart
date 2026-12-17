// DESIGN ONLY. Explicit proof fixtures; never inferred from an empty-looking diagram.
import {resetWorkbench,workbench,type Part} from './storageWorkbenchPrototype'
export const gptReviewCases=[
 {id:'gpt-empty',label:'GPT 初始化 · 已核实空盘',scene:'a',part:'sdd-free'},
 {id:'gpt-empty-mbr',label:'空 MBR · 无原分区',scene:'a',part:'sdd-free'},
 {id:'gpt-raw',label:'GPT · 已有未格式化分区',scene:'a',part:'sdd1'},
 {id:'gpt-mbr',label:'MBR · 两个普通主分区',scene:'a',part:'sdd1'},
 {id:'gpt-system',label:'MBR · 系统盘保护',scene:'a',part:'sdd1'},
 {id:'gpt-whole-ext4',label:'无分区表 · 整盘 EXT4',scene:'a',part:'sdd'},
 {id:'gpt-extended',label:'MBR · 扩展及逻辑分区',scene:'a',part:'sdd5'},
 {id:'gpt-hybrid',label:'混合分区表 · 禁止重建',scene:'a',part:'sdd1'},
 {id:'gpt-damaged',label:'分区表损坏 · 保留记录',scene:'a',part:'sdd1'},
 {id:'gpt-unknown',label:'分区表尚未核实',scene:'a',part:'sdd-free'},
 {id:'gpt-managed',label:'MBR · LightHost 管理',scene:'a',part:'sdd1'},
]
export function seedGPTReview(id:string){
 resetWorkbench('normal')
 const d=workbench.drives.find(d=>d.id==='sdd')!
 d.size=64;d.model='NAS HDD 64GB（设计示例）';d.partitionTable='mbr';d.layoutProof='mbr-primary'
 const part=(id:string,start:number,size:number,extra:Partial<Part>={}):Part=>({id,start,size,name:'已有文件',kind:'files',fs:'EXT4',used:3,mount:'',...extra})
 d.parts=[part('sdd1',1/1024,16,{mount:'/mnt/family',mountConfig:{uuid:'DEMO-MBR-1',path:'/mnt/family',enabled:true}}),part('sdd2',16+1/1024,8,{fs:'vfat'}),part('sdd-free',24+1/1024,40-1/1024,{kind:'free',fs:'—',used:0,name:'未分配'})]
 if(['gpt-empty','gpt-empty-mbr','gpt-unknown'].includes(id)){d.partitionTable=id==='gpt-empty'?'none':id==='gpt-empty-mbr'?'mbr':'unknown';d.layoutProof=id==='gpt-empty'?'empty':id==='gpt-empty-mbr'?'mbr-primary':'unknown';d.parts=[part('sdd-free',0,64,{kind:'free',fs:'—',used:0,name:'未分配'})]}
 if(id==='gpt-raw'){d.partitionTable='gpt';d.layoutProof=undefined;d.parts[0].kind='raw';d.parts[0].fs='未格式化';d.parts[0].mount='';d.parts[0].used=0;d.parts[1].kind='raw';d.parts[1].fs='未格式化';d.parts[1].used=0}
 if(id==='gpt-system'){d.parts[0].protected=true;d.parts[0].kind='system';d.parts[0].mount='/'}
 if(id==='gpt-whole-ext4'){d.partitionTable='none';d.layoutProof='unknown';d.parts=[part('sdd',0,64,{mount:'/mnt/family'})]}
 if(id==='gpt-extended'){d.layoutProof='mbr-extended';d.parts[1].id='sdd5';d.parts[1].name='扩展分区内的逻辑分区'}
 if(id==='gpt-hybrid')d.layoutProof='hybrid'
 if(id==='gpt-damaged'){d.partitionTable='unknown';d.layoutProof='damaged'}
 if(id==='gpt-managed'){d.parts[0].kind='hosts';d.parts[0].owner='LightHost';d.parts[0].fs='LVM2_member';d.parts[0].mount=''}
}
