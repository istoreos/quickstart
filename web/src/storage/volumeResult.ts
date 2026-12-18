import type {StorageResource} from './types'
import type {VolumePlanSummary} from './layoutClient'
import {filesystemFor} from './diskLayout'

export function verifiedVolumeDeletion(volumeId:string|undefined,resources:StorageResource[],fresh:boolean,state?:string):boolean{
 return !!volumeId&&fresh&&state==='succeeded'&&!resources.some(r=>r.kind==='lv'&&r.details?.systemVolumeID===volumeId)
}

// A task's success is necessary; a fresh, uniquely bound actual result is also
// required before offering a follow-up. A new filesystem has no UUID at review.
export function verifiedVolumeResult(summary:VolumePlanSummary,action:string,resources:StorageResource[],fresh:boolean,state?:string):boolean{
 if(state!=='succeeded'||!fresh)return false
 const matches=resources.filter(r=>r.kind==='lv'&&r.details?.systemVolumeID===summary.id)
 if(matches.length!==1)return false
 const r=matches[0],f=filesystemFor(r,resources)
 if(r.readState!=='fresh'||!r.identity.reliable||r.owner!=='system'||r.protected||r.capacity.blockBytes!==summary.bytes)return false
 if(summary.initialization==='raw')return r.details?.systemVolumeState==='unformatted'&&!f&&!r.filesystem&&!r.mounts.length
 if(!f||f.readState!=='fresh'||!f.identity.reliable||!f.identity.uuid||f.filesystem!=='ext4'||f.protected)return false
 if(summary.fsUUID&&f.identity.uuid!==summary.fsUUID)return false
 if(!summary.fsUUID&&!['formatted','mounted'].includes(r.details?.systemVolumeState||''))return false
 if(action==='unmount-system-volume')return !f.mounts.length
 if(action==='release-system-volume-mount')return !f.mounts.length&&!f.details?.configuredMount&&!r.details?.configuredMount
 if(['grow-system-volume','grow-system-filesystem'].includes(action))return f.capacity.filesystemBytes===summary.bytes
 return summary.initialization==='mount'?f.mounts.length===1&&f.mounts[0]===summary.mountPoint:!f.mounts.length
}
