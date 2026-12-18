export type StorageCloseDisposition='restore-origin'|'dismiss-origin'

export function restoreStorageOrigin(disposition:StorageCloseDisposition='restore-origin'):boolean{
 return disposition==='restore-origin'
}
