import type {ReviewVolume} from './storagePoolsReviewPrototype'

export type RecoveryMountState='unknown'|'mounted'|'offline'

export function recoveryMountState(volume:ReviewVolume|undefined,override='',businessState=''):RecoveryMountState{
 if(['unknown','mounted','offline'].includes(override))return override as RecoveryMountState
 if(businessState==='mounted')return 'mounted'
 if(volume?.filesystem?.format!=='ext4'||!volume.filesystem.trusted)return 'unknown'
 if(volume.mountPreview?.verified)return 'mounted'
 if(!volume.mountPreview&&!volume.attached&&!volume.filesystem.binding)return 'offline'
 return 'unknown'
}
