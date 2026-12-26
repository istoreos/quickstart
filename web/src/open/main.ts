import {readInstalledApplications} from '../home/installedAppsClient'
import {resolveAppEntryResult} from '../home/appEntryClient'
import {appOpenUrl} from '../home/appOpenUrl'
import type {HomeApplication} from '../home/homeApplications'

const root=document.querySelector<HTMLElement>('[data-quickstart-app-open]')!
const title=root.querySelector<HTMLElement>('[data-open-title]')!
const description=root.querySelector<HTMLElement>('[data-open-description]')!
const appName=root.querySelector<HTMLElement>('[data-open-app-name]')!
const status=root.querySelector<HTMLElement>('[data-open-status]')!
const retry=root.querySelector<HTMLButtonElement>('[data-open-retry]')!
const config=root.querySelector<HTMLAnchorElement>('[data-open-config]')!
const english=!document.documentElement.lang.toLowerCase().startsWith('zh')
const t=(zh:string,en:string)=>english?en:zh
const id=new URLSearchParams(window.location.search).get('id')||''
let generation=0,controller:AbortController|undefined,knownApp:HomeApplication|undefined

async function phase<T>(milliseconds:number,work:(signal:AbortSignal)=>Promise<T>):Promise<T>{
 const current=new AbortController();controller=current
 const timer=window.setTimeout(()=>current.abort(),milliseconds)
 try{return await work(current.signal)}
 catch(error){if(current.signal.aborted)throw new Error('timeout');throw error}
 finally{window.clearTimeout(timer);if(controller===current)controller=undefined}
}

async function open(){
 const ticket=++generation;controller?.abort();knownApp=undefined
 root.dataset.openState='loading'
 retry.hidden=true;config.hidden=true;appName.hidden=true;appName.textContent=''
 title.textContent=t('正在打开应用','Opening application')
 description.textContent=t('正在检查应用入口，准备好后会自动跳转。','Checking the application entry. You will be redirected automatically.')
 status.textContent=t('正在读取应用信息…','Loading application details…')
 try{
  // Only the application identity comes from the URL. All launch metadata is
  // read from the software centre on this new page.
  appOpenUrl(id)
  const apps=await phase(8000,signal=>readInstalledApplications(signal))
  if(ticket!==generation)return
  const app=apps.find(row=>row.id===id)
  if(!app)throw new Error('uninstalled')
  knownApp=app
  appName.textContent=english?app.en:app.zh
  appName.hidden=false
  if(app.path){config.href=app.path;config.hidden=false}
  status.textContent=t('正在检查可用入口…','Checking available entry…')
  const result=await phase(5000,signal=>resolveAppEntryResult(app,window.location.href,signal))
  if(ticket!==generation)return
  root.dataset.openState='ready'
  status.textContent=t('已找到入口，正在跳转…','Entry found. Redirecting…')
  window.location.replace(result.target)
 }catch(error){
  if(ticket!==generation)return
  const code=error instanceof Error?error.message:'error'
  root.dataset.openState='error'
  title.textContent=t('暂时无法打开应用','Unable to open application')
  description.textContent=code==='permission'?
   t('登录可能已失效。重新加载页面可返回登录流程。','Your session may have expired. Reload this page to sign in again.'):
   t('可再试一次；如果应用设置入口可用，也能手动打开。','Try again. You can also open the application settings when available.')
  status.textContent=code==='invalid-app'?t('应用标识无效。','Invalid application ID.'):
   code==='uninstalled'?t('应用未安装或已移除。','Application is not installed.'):
   code==='permission'?t('登录已失效，请重新登录。','Session expired. Please sign in again.'):
   code==='timeout'?t('打开应用超时，请重试。','Opening timed out. Please retry.'):
   code==='no-entry'?t('应用没有可用入口。','No application entry is available.'):
   t('暂时无法打开应用，请重试。','Unable to open the application. Please retry.')
  retry.hidden=false
  config.hidden=!knownApp?.path
 }
}

retry.addEventListener('click',()=>{void open()})
void open()
