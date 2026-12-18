// Reuse original assertions unchanged; only retarget the owned preview port and output.
const fs=require('node:fs'),path=require('node:path'),{spawnSync}=require('node:child_process');
const root=path.resolve(__dirname,'../../../..'),out=path.resolve(process.env.OUTPUT_DIR||path.join(__dirname,'regressions-r1'));fs.mkdirSync(out,{recursive:false});
const cases=[['sandbox','storage-sandbox-20261130/review.cjs'],['native-entry','storage-sandbox-20261130/native-entry.cjs'],['slider','storage-home-popup-20261129/quick-slider.cjs'],['scroll','storage-page-scroll-20261129/review.cjs'],['restore-failure','storage-restore-failure-20261201/review.cjs'],['reset-config','storage-reset-config-20261201/review.cjs']],report={status:'running-design-only',cases:[]};
const save=()=>fs.writeFileSync(path.join(out,'review.json'),JSON.stringify(report,null,2)+'\n');
for(const [name,relative] of cases){const file=path.join(root,'docs/product/ui-design',relative),target=path.join(out,name);const entry={name,source:relative,status:'running'};report.cases.push(entry);save();
 const runner="const fs=require('node:fs'),Module=require('node:module'),path=require('node:path'),file=process.env.REVIEW_SOURCE;const m=new Module(file,module);m.filename=file;m.paths=Module._nodeModulePaths(path.dirname(file));m._compile(fs.readFileSync(file,'utf8').replaceAll('5180','5182').replaceAll('5181','5182'),file)";
 const log=fs.openSync(path.join(out,name+'.log'),'wx'),result=spawnSync(process.execPath,['-e',runner],{cwd:root,env:{...process.env,REVIEW_SOURCE:file,OUTPUT_DIR:target},stdio:['ignore',log,log]});fs.closeSync(log);entry.exitCode=result.status;
 const proof=path.join(target,'review.json');if(fs.existsSync(proof)){const v=JSON.parse(fs.readFileSync(proof));entry.status=v.status;entry.checks=v.checks?.length;entry.screens=v.screens?.length}
 if(result.status!==0){report.status='failed-design-only';save();process.exitCode=1;break}save();console.log(JSON.stringify(entry));
}
if(!process.exitCode){report.status='passed-design-only';report.checks=report.cases.reduce((n,c)=>n+c.checks,0);report.screens=report.cases.reduce((n,c)=>n+c.screens,0);save();console.log(JSON.stringify({status:report.status,checks:report.checks,screens:report.screens}))}
