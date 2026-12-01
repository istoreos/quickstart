import {readJsonResponse,type Operation} from '../backend/capabilities'
export type SystemAction='password'|'reboot'|'poweroff'|'modules'|'token'
export const systemOperations:Record<SystemAction,Operation>={password:'system.password.configure',reboot:'system.reboot',poweroff:'system.poweroff',modules:'system.modules.configure',token:'system.token.read'}
const paths:Record<SystemAction,string>={password:'setPassword',reboot:'reboot',poweroff:'poweroff',modules:'module-settings',token:'getToken'}
// The component owns this single waiter. Closing it never retries a mutation;
// accepted work remains owned by the server even when fetch is aborted.
export class SystemClient {
 private controller?:AbortController
 private generation=0
 constructor(private allowed:()=>ReadonlySet<Operation>){}
 pause(){this.generation++;this.controller?.abort()}
 async run(action:SystemAction,body?:unknown):Promise<any>{
  if(!this.allowed().has(systemOperations[action]))throw new Error('permission')
  if(this.controller)throw new Error('busy')
  const controller=new AbortController(),generation=this.generation;this.controller=controller
  const timer=setTimeout(()=>controller.abort(),10000)
  try{
   const response=await fetch('/cgi-bin/luci/istore/system/'+paths[action]+'/',{method:action==='token'?'GET':'POST',credentials:'same-origin',cache:'no-store',headers:action==='token'?{}:{'Content-Type':'application/json'},body:action==='token'?undefined:JSON.stringify(body??{}),signal:controller.signal})
   const value=await readJsonResponse(response)
   if(generation!==this.generation||!this.allowed().has(systemOperations[action]))throw new Error('permission')
   if(!response.ok||value?.error||value?.success!==undefined&&value.success!==0)throw new Error(value?.success===-1001?'permission':'failed')
   return value
  }catch(error){
   if(error instanceof Error&&['permission','failed'].includes(error.message))throw error
   throw new Error(action==='token'?'unavailable':'uncertain')
  }finally{clearTimeout(timer);if(this.controller===controller)this.controller=undefined}
 }
}
