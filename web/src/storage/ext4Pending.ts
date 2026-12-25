import type {LayoutDraft} from './layoutClient'
export interface Ext4DraftItem {operation:LayoutDraft;name:string;path:string}
const storageKey='quickstart.storage.pending.v1'
const kinds=new Set(['mount-existing-ext4','unmount','mount-existing-filesystem','unmount-filesystem','format-ext4','prepare-ext4-disk','create-ext4-in-range','delete-unused-partition','prepare-purpose-layout','create-system-pool','create-system-volume','grow-system-volume','grow-system-filesystem','delete-system-volume','finish-system-volume','initialize-system-volume','mount-system-volume','unmount-system-volume','release-system-volume-mount','reformat-system-volume','finish-reformat-system-volume'])
export function readPending():{key:string;drafts:Ext4DraftItem[]}{
  try{const raw=JSON.parse(sessionStorage.getItem(storageKey)||'null');if(raw&&typeof raw.key==='string'&&/^[a-f0-9]{32}$/.test(raw.key)&&Array.isArray(raw.drafts)&&raw.drafts.length<=16&&raw.drafts.every((d:Ext4DraftItem)=>d&&typeof d.name==='string'&&typeof d.path==='string'&&d.operation&&kinds.has(d.operation.kind)&&typeof d.operation.resourceId==='string'&&(!('mountPoint'in d.operation)||typeof d.operation.mountPoint==='string')))return raw}catch{}
  return {key:'',drafts:[]}
}
export function savePending(key:string,drafts:Ext4DraftItem[]){try{if(key)sessionStorage.setItem(storageKey,JSON.stringify({key,drafts}));else sessionStorage.removeItem(storageKey)}catch{/* Memory state remains valid when browser storage is unavailable. */}}
