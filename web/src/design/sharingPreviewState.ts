import {reactive} from 'vue'
import {previewSharingShares,previewSharingUsers,type PreviewPermission,type PreviewShare,type PreviewUser} from './sharingPreviewFixture'

export type SharingDependencyState='ready'|'missing'|'installing'|'error'
export type ShareWizardResult={name:string;path:string;samba:boolean;webdav:boolean;user:string;permission:'rw'|'ro';newUser?:{name:string;comment:string;password:string}}

export type SharingPreviewState={
  scenario:string
  users:PreviewUser[]
  shares:PreviewShare[]
  enabled:boolean
  sambaEnabled:boolean
  webdavEnabled:boolean
  anonymous:boolean
  webdavPort:number
  dependency:SharingDependencyState
  notice:string
}

export const sharingPreviewState=reactive<SharingPreviewState>({
  scenario:'',users:[],shares:[],enabled:true,sambaEnabled:true,webdavEnabled:true,anonymous:false,webdavPort:8888,dependency:'ready',notice:'',
})

const emptyScenarios=new Set(['business-missing','sharing-empty'])
const singleScenarios=new Set(['sharing-single'])

function cloneUsers(){return previewSharingUsers.map(user=>({...user}))}
function cloneShares(){return previewSharingShares.map(share=>({...share,permissions:{...share.permissions}}))}

export function ensureSharingPreviewState(scenario:string,force=false){
  if(!force&&sharingPreviewState.scenario===scenario)return sharingPreviewState
  sharingPreviewState.scenario=scenario
  const nextUsers=emptyScenarios.has(scenario)?[]:cloneUsers()
  const nextShares=emptyScenarios.has(scenario)?[]:cloneShares()
  sharingPreviewState.users.splice(0,sharingPreviewState.users.length,...(singleScenarios.has(scenario)?nextUsers.slice(0,1):nextUsers))
  sharingPreviewState.shares.splice(0,sharingPreviewState.shares.length,...(singleScenarios.has(scenario)?nextShares.slice(0,1):nextShares))
  sharingPreviewState.enabled=true
  sharingPreviewState.sambaEnabled=true
  sharingPreviewState.webdavEnabled=true
  sharingPreviewState.anonymous=false
  sharingPreviewState.webdavPort=8888
  sharingPreviewState.dependency=scenario==='sharing-package-missing'?'missing':scenario==='sharing-package-error'?'error':'ready'
  sharingPreviewState.notice=''
  return sharingPreviewState
}

export function savePreviewShare(share:PreviewShare){
  const index=sharingPreviewState.shares.findIndex(item=>item.id===share.id)
  const copy={...share,permissions:{...share.permissions}}
  if(index<0)sharingPreviewState.shares.push(copy)
  else sharingPreviewState.shares.splice(index,1,copy)
}

export function removePreviewShare(id:string){
  const index=sharingPreviewState.shares.findIndex(item=>item.id===id)
  if(index>=0)sharingPreviewState.shares.splice(index,1)
}

export function savePreviewUser(user:PreviewUser,previousId=''){
  const index=sharingPreviewState.users.findIndex(item=>item.id===(previousId||user.id))
  if(index<0){
    sharingPreviewState.users.push({...user})
    for(const share of sharingPreviewState.shares)share.permissions[user.id]='none'
    return
  }
  const oldId=sharingPreviewState.users[index].id
  sharingPreviewState.users.splice(index,1,{...user})
  if(oldId!==user.id)for(const share of sharingPreviewState.shares){share.permissions[user.id]=share.permissions[oldId]||'none';delete share.permissions[oldId]}
}

export function removePreviewUser(id:string){
  const index=sharingPreviewState.users.findIndex(item=>item.id===id)
  if(index>=0)sharingPreviewState.users.splice(index,1)
  for(const share of sharingPreviewState.shares)delete share.permissions[id]
}

export function addShareFromWizard(payload:ShareWizardResult){
  if(payload.newUser&&!sharingPreviewState.users.some(user=>user.id===payload.newUser?.name))savePreviewUser({id:payload.newUser.name,name:payload.newUser.name,comment:payload.newUser.comment})
  const permissions:Record<string,PreviewPermission>={}
  for(const user of sharingPreviewState.users)permissions[user.id]=user.id===payload.user?payload.permission:'none'
  savePreviewShare({id:`share-${Date.now()}`,name:payload.name,path:payload.path,samba:payload.samba,webdav:payload.webdav,guest:'none',permissions})
}

export function uniqueShareName(name:string,exceptId=''){
  return !sharingPreviewState.shares.some(share=>share.id!==exceptId&&share.name.toLowerCase()===name.toLowerCase())
}

export function uniqueUserName(name:string,exceptId=''){
  return !sharingPreviewState.users.some(user=>user.id!==exceptId&&user.name.toLowerCase()===name.toLowerCase())
}
