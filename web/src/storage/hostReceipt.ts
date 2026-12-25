// Shared browser wire contract with LightHost. These IDs never authorize work;
// the original API owns tasks, signatures and identity checks.
export const hostPendingStore='quickstart.storage.lighthost.pending.v1'
export const hostAcceptedStore='quickstart.storage.lighthost.accepted.v1'
const keyPattern=/^[a-f0-9]{32}$/,idPattern=/^[a-f0-9]{64}$/
export function readHostReceipt(local:Storage,legacy:Storage){
 try{const pending=local.getItem(hostPendingStore)||'',old=legacy.getItem(hostPendingStore)||'',raw=local.getItem(hostAcceptedStore),accepted=raw?JSON.parse(raw):null
  if(pending&&!keyPattern.test(pending)||old&&!keyPattern.test(old)||accepted&&(!keyPattern.test(accepted.key)||!idPattern.test(accepted.id)))return {pending:'',taskId:'',acceptedKey:'',invalid:true}
  return {pending:pending||(old&&old!==accepted?.key?old:''),taskId:accepted?.id||'',acceptedKey:accepted?.key||'',invalid:false}
 }catch{return {pending:'',taskId:'',acceptedKey:'',invalid:true}}
}
export function clearHostPending(local:Storage,legacy:Storage,key:string){if(local.getItem(hostPendingStore)===key)local.removeItem(hostPendingStore);if(legacy.getItem(hostPendingStore)===key)legacy.removeItem(hostPendingStore)}
export function clearHostAccepted(local:Storage,legacy:Storage,id:string){const current=readHostReceipt(local,legacy);if(current.invalid||current.pending||current.taskId!==id)throw new Error('原任务回执已变化，请重新读取');local.removeItem(hostAcceptedStore)}
export function acceptHostReceipt(local:Storage,legacy:Storage,key:string,id:string){
 const current=readHostReceipt(local,legacy)
 if(!keyPattern.test(key)||!idPattern.test(id)||current.invalid||current.pending!==key&&!( !current.pending&&current.acceptedKey===key&&current.taskId===id))throw new Error('原提交回执已变化，请先查询原任务。')
 local.setItem(hostAcceptedStore,JSON.stringify({key,id}));clearHostPending(local,legacy,key)
}
export function hostSettingsURL(ownerURL:'/apps/lighthost/',resourceId?:string){
 if(ownerURL!=='/apps/lighthost/')throw new Error('LightHost 所属入口尚未核实')
 return ownerURL+'settings/storage'+(resourceId&&/^[A-Za-z0-9:._-]{1,256}$/.test(resourceId)?'?resource='+encodeURIComponent(resourceId):'')
}
