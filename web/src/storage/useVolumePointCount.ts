import {onBeforeUnmount,ref,watch} from 'vue'
import type {StorageResource} from './types'
import {sourceInResource} from './presentation'
import {decodeRecovery,recoveryRequest} from './recoveryClient'

export function useVolumePointCount(resource:()=>StorageResource,resources:()=>StorageResource[]){
 const count=ref<number|null>(null)
 let controller:AbortController|undefined
 watch([resource,resources],async()=>{
  controller?.abort()
  const current=new AbortController()
  controller=current
  count.value=null
  try{
   const status=decodeRecovery(await recoveryRequest('recovery/',undefined,current.signal))
   if(current.signal.aborted||status.partial)return
   const sources=status.sources.filter(source=>sourceInResource(source,resource(),resources()))
   count.value=status.points.filter(point=>point.state==='available'&&sources.some(source=>source.id===point.sourceId&&source.owner===point.owner)).length
  }catch{/* Leave the count unknown when the service is unavailable. */}
 },{immediate:true})
 onBeforeUnmount(()=>controller?.abort())
 return count
}
