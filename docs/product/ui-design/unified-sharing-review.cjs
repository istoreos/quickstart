const {execFileSync}=require('node:child_process')
const path=require('node:path')

const root=__dirname
const reviews=[
 ['首页卡片与磁盘卡片对齐','sharing-card-alignment-review.cjs'],
 ['文件共享管理闭环','sharing-management-review.cjs'],
 ['文件共享生产 API 接入','sharing-production-review.cjs'],
 ['首页文件共享生产数据接入','sharing-home-production-review.cjs'],
 ['磁盘准备与共享向导衔接','home-storage-safety-review.cjs'],
]

const results=[]
for(const [name,file] of reviews){
 const output=execFileSync(process.execPath,[path.join(root,file)],{cwd:path.join(root,'../../..'),env:process.env,encoding:'utf8',stdio:['ignore','pipe','inherit']}).trim()
 results.push({name,file,status:'passed',output:output.split('\n').at(-1)})
}

console.log(JSON.stringify({status:'passed',scope:'当前 Quickstart 首页、文件共享二级页和磁盘安全衔接',reviews:results},null,2))
