import {readJsonResponse,type Operation} from '../backend/capabilities'
export const webhookEvents=['new_device','gateway_failover','policy_changed','quota_exceeded'] as const
export class AuditClient {
 private controller?:AbortController
 private generation=0
 constructor(private allowed:()=>ReadonlySet<Operation>){}
 pause(){this.generation++;this.controller?.abort()}
 async configure(enabled:boolean,url:string,events:string[]):Promise<any>{
  if(!this.allowed().has('audit.webhook.configure'))throw new Error('permission')
  if(this.controller)throw new Error('busy')
  if(enabled&&(url.length>2048||!events.length||events.some(e=>!webhookEvents.includes(e as any))))throw new Error('invalid')
  const controller=new AbortController(),generation=this.generation;this.controller=controller
  const timer=setTimeout(()=>controller.abort(),8000)
  try{
   const response=await fetch('/cgi-bin/luci/istore/lanctrl/v2/network-webhook/',{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json'},body:JSON.stringify(enabled?{enabled:true,url,events}:{enabled:false}),signal:controller.signal})
   const value=await readJsonResponse(response)
   if(generation!==this.generation||!this.allowed().has('audit.webhook.configure'))throw new Error('permission')
   if(!response.ok||value?.error||value?.success!==undefined&&value.success!==0||!value?.result)throw new Error('failed')
   if(value.result.error)throw new Error('invalid')
   return value.result
  }catch(error){
   if(error instanceof Error&&['permission','invalid','failed'].includes(error.message))throw error
   throw new Error('uncertain')
  }finally{clearTimeout(timer);if(this.controller===controller)this.controller=undefined}
 }
}
