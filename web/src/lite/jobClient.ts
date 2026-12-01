import {readEnvelope,readJsonResponse,type Operation} from '../backend/capabilities'
export type Progress={jobId:string,state:string,version?:string,error?:string,phase?:string}
function cancelled(){return new DOMException('Cancelled','AbortError')}
function delay(signal:AbortSignal) {
  return new Promise<void>((resolve,reject)=>{
    if(signal.aborted){reject(cancelled());return}
    const abort=()=>{clearTimeout(timer);signal.removeEventListener('abort',abort);reject(cancelled())}
    const timer=setTimeout(()=>{signal.removeEventListener('abort',abort);resolve()},250)
    signal.addEventListener('abort',abort,{once:true})
  })
}
export class JobClient {
  private controller?:AbortController
  private generation=0
  private closed=false
  constructor(private allowed:()=>ReadonlySet<Operation>){}
  pause(){this.generation++;this.controller?.abort()}
  close(){this.closed=true;this.pause()}
  async preview(path:string,capability:Operation,body:Record<string,unknown>):Promise<any> {
    if(this.closed||!this.allowed().has(capability))throw Error('unsupported')
    if(this.controller)throw Error('busy')
    const encoded=JSON.stringify(body)
    if(new TextEncoder().encode(encoded).length>32768)throw Error('request-limit')
    const controller=new AbortController();this.controller=controller;const generation=this.generation
    const deadline=setTimeout(()=>controller.abort(),8000)
    try{
      const response=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json'},credentials:'same-origin',cache:'no-store',signal:controller.signal,body:encoded})
      const value=await readJsonResponse(response)
      if(this.closed||generation!==this.generation||controller.signal.aborted||!this.allowed().has(capability))throw cancelled()
      if(!response.ok||value.error||value.success!==undefined&&value.success!==0)throw Error(value.success===-1001?'permission':typeof value.error==='string'?value.error:'unavailable')
      if(!value.result||typeof value.result!=='object'||Array.isArray(value.result))throw Error('invalid-response')
      return value.result
    }finally{clearTimeout(deadline);if(this.controller===controller)this.controller=undefined}
  }
  async resume(jobId:string,capability:Operation,progress:(report:Progress)=>void):Promise<Progress> {
    if(this.closed||!this.allowed().has(capability)||!this.allowed().has('home.jobs.read'))throw Error('unsupported')
    if(!/^[a-f0-9-]{1,80}$/.test(jobId))throw Error('invalid-response')
    if(this.controller)throw Error('busy')
    const controller=new AbortController();this.controller=controller;const generation=this.generation
    const deadline=setTimeout(()=>controller.abort(),30000)
    try {
      for(let i=0;i<120;i++){
        if(this.closed||generation!==this.generation||controller.signal.aborted||!this.allowed().has(capability)||!this.allowed().has('home.jobs.read'))throw cancelled()
        const value=await readEnvelope('/cgi-bin/luci/istore/rust/v1/home/jobs/'+jobId+'/',controller.signal)
        if(this.closed||generation!==this.generation||controller.signal.aborted||!this.allowed().has(capability)||!this.allowed().has('home.jobs.read'))throw cancelled()
        const report=value.result as Progress
        if(!report||report.jobId!==jobId||!['queued','running','succeeded','failed','expired','interrupted'].includes(report.state))throw Error('invalid-response')
        progress(report)
        if(report.state==='succeeded')return report
        if(report.state==='failed')throw Error(report.error||'unavailable')
        if(report.state==='expired'||report.state==='interrupted')throw Error('outcome-unknown')
        await delay(controller.signal)
      }
      throw Error('outcome-unknown')
    }finally{clearTimeout(deadline);if(this.controller===controller)this.controller=undefined}
  }
  async submit(path:string,capability:Operation,body:Record<string,unknown>,progress:(report:Progress)=>void):Promise<Progress> {
    const supported=()=>this.allowed().has(capability)&&this.allowed().has('home.jobs.read')
    if(this.closed||!supported())throw Error('unsupported')
    if(this.controller)throw Error('busy')
    const encoded=JSON.stringify(body)
    if(new TextEncoder().encode(encoded).length>48*1024)throw Error('request-limit')
    const controller=new AbortController();this.controller=controller;const generation=this.generation
    const active=()=>!this.closed&&generation===this.generation&&!controller.signal.aborted&&supported()
    const deadline=setTimeout(()=>controller.abort(),30000)
    try{
      const response=await fetch(path,{method:'POST',headers:{'Content-Type':'application/json'},credentials:'same-origin',cache:'no-store',signal:controller.signal,body:encoded})
      const value=await readJsonResponse(response)
      if(!active())throw cancelled()
      if(!response.ok||value.error||value.success!==undefined&&value.success!==0)throw Error(value.success===-1001?'permission':typeof value.error==='string'?value.error:'unavailable')
      let report=value.result as Progress
      if(!report||typeof report.jobId!=='string'||!/^[a-f0-9-]{1,80}$/.test(report.jobId)||report.state!=='queued')throw Error('invalid-response')
      progress(report)
      for(let i=0;i<120;i++){
        if(!active())throw cancelled()
        const result=await readEnvelope('/cgi-bin/luci/istore/rust/v1/home/jobs/'+report.jobId+'/',controller.signal)
        if(!active())throw cancelled()
        if(!result.result||result.result.jobId!==report.jobId||!['queued','running','succeeded','failed','expired','interrupted'].includes(result.result.state))throw Error('invalid-response')
        report=result.result;progress(report)
        if(report.state==='succeeded')return report
        if(report.state==='failed')throw Error(report.error||'unavailable')
        if(report.state==='expired'||report.state==='interrupted')throw Error('outcome-unknown')
        await delay(controller.signal)
      }
      throw Error('outcome-unknown')
    }finally{clearTimeout(deadline);if(this.controller===controller)this.controller=undefined}
  }
}
