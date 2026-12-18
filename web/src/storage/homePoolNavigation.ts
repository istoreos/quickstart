import type {StorageResource} from './types'
import {regionUse} from './diskLayout'
import {poolEntries} from './poolView'
import {descendsFrom} from './presentation'

export interface HomePoolDestination {poolId?:string;source:string}

// Home only decides where to navigate. Pool ownership and all operations stay
// in the storage workspace, where the complete inventory is available again.
export function homePoolDestination(region:StorageResource,resources:StorageResource[]):HomePoolDestination|undefined{
 const use=regionUse(region,resources)
 if(!['apps','hosts'].includes(use))return
 const matches=poolEntries(resources).filter(entry=>entry.group&&descendsFrom(entry.group.id,region.id,resources))
 return {poolId:matches.length===1?matches[0].resource.id:undefined,source:region.currentPath}
}
