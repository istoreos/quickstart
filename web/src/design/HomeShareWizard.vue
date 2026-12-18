<!-- Shared homepage flow: production uses live disk/share actions; preview uses fixtures. -->
<template>
  <NetworkWidgetDialog :title="t('局域网共享向导','LAN sharing setup')" medium @close="$emit('close')">
    <div class="home-share-wizard" data-home-share-wizard :data-step="step">
      <ol class="share-steps" :aria-label="t('配置步骤','Setup steps')">
        <li v-for="(item,index) in steps" :key="item" :class="{'qs-share-step-current':step===index,'qs-share-step-complete':step>index}"><b>{{step>index?'✓':index+1}}</b><span>{{item}}</span></li>
      </ol>

      <section v-if="step===0" class="wizard-stage location-stage">
        <header><h3>{{t('选择要共享的硬盘位置','Choose a disk location to share')}}</h3></header>
        <div class="location-groups" data-share-location-list>
          <section v-if="readyLocations.length" class="location-group qs-share-location-group-ready" data-location-group="ready">
            <div class="location-group-heading"><span><strong>{{t('可直接共享','Ready to share')}}</strong><small>{{t('已挂载的文件分区','Mounted file partitions')}}</small></span><b>{{readyLocations.length}}</b></div>
            <div class="location-list">
              <article v-for="row in readyLocations" :key="row.id" :class="['location-row',`qs-share-location-${row.state}`,{'qs-share-location-selected':selected?.id===row.id}]" :data-share-location="row.id">
                <button type="button" class="location-choice" @click="selectLocation(row)">
                  <span class="disk-glyph">▤</span><span><strong>{{row.diskLabel}} · {{row.partLabel}}</strong><span class="qs-share-path">{{row.mountPoint}}</span><small>{{row.fs.toUpperCase()}} · {{row.readOnly?t('只读共享','Read-only share'):t('可读写','Read/write')}}</small></span><i class="choice-mark">{{selected?.id===row.id?'✓':''}}</i>
                </button>
              </article>
            </div>
          </section>

          <section v-if="preparationLocations.length" class="location-group qs-share-location-group-preparation" data-location-group="preparation">
            <div class="location-group-heading"><span><strong>{{t('需要先准备','Preparation needed')}}</strong><small>{{t('在磁盘管理中处理后再共享','Prepare it in Disk Management first')}}</small></span><b>{{preparationLocations.length}}</b></div>
            <div class="location-list">
              <article v-for="row in preparationLocations" :key="row.id" :class="['location-row',`qs-share-location-${row.state}`]" :data-share-location="row.id">
                <div class="location-choice static">
                  <span class="disk-glyph">▤</span><span><strong>{{row.diskLabel}} · {{row.partLabel}}</strong><span class="qs-share-path">{{row.mountPoint||t('尚未形成可用挂载点','No usable mount point yet')}}</span><small>{{row.message}}</small></span>
                  <button type="button" @click="prepare(row)">{{row.actionLabel}}</button>
                </div>
              </article>
            </div>
          </section>

          <div v-if="!readyLocations.length&&!preparationLocations.length" class="no-share-location" data-no-share-location>
            <span class="disk-glyph">▤</span><strong>{{t('当前没有可共享的存储位置','No storage location is ready to share')}}</strong>
            <p>{{t('系统盘不能作为共享位置。请接入数据盘，或先在磁盘管理中准备非系统分区。','The system disk cannot be shared. Connect a data disk or prepare a non-system partition in Disk Management.')}}</p>
            <button type="button" @click="openStorageOverview">{{t('打开磁盘管理','Open Disk Management')}}</button>
          </div>

          <details v-if="blockedLocations.length" class="blocked-locations" data-location-group="blocked">
            <summary><span>{{t('不可用于共享的位置','Locations unavailable for sharing')}}</span><b>{{blockedLocations.length}}</b><small>{{t('系统、受保护或由其他服务管理','System, protected, or managed elsewhere')}}</small></summary>
            <div class="blocked-location-list">
              <div v-for="row in blockedLocations" :key="row.id"><span><strong>{{row.diskLabel}} · {{row.partLabel}}</strong><small>{{row.message}}</small></span><b>{{t('受保护','Protected')}}</b></div>
            </div>
          </details>
        </div>
        <div class="wizard-actions"><button type="button" class="qs-share-secondary" @click="$emit('close')">{{t('取消','Cancel')}}</button><button type="button" class="qs-share-primary" :disabled="!selected" @click="step=1">{{t('下一步：共享目录','Next: folder')}}</button></div>
      </section>

      <section v-else-if="step===1" class="wizard-stage">
        <header><h3>{{t('设置共享目录与访问方式','Choose the folder and access methods')}}</h3><p>{{t('共享整个挂载点，或在其中指定一个子目录；不会更改磁盘格式。','Share the mount point or a folder inside it. The disk format is not changed.')}}</p></header>
        <div class="selected-location"><span>▤</span><div><strong>{{selected?.diskLabel}} · {{selected?.partLabel}}</strong><span class="qs-share-path">{{selected?.mountPoint}}</span></div><button @click="step=0">{{t('更换','Change')}}</button></div>
        <label class="field-label">{{t('子目录（可选）','Folder inside the disk (optional)')}}<div class="path-composer"><span class="qs-share-path">{{selected?.mountPoint}}/</span><input v-model.trim="folder" :placeholder="t('例如 photos','e.g. photos')" aria-label="子目录（可选）"/></div><small>{{t('留空表示共享整个挂载点；输入目录后将自动创建该目录。','Leave empty to share the mount point; a named folder will be created if needed.')}}</small></label>
        <label class="field-label">{{t('共享名称','Share name')}}<input v-model.trim="shareName" aria-label="共享名称" placeholder="family-files" maxlength="15"/><small>{{t('小写字母开头，最多 15 个字符，可使用数字、_ 和 -','Start with a lowercase letter; up to 15 characters; digits, _ and - are allowed')}}</small></label>
        <fieldset><legend>{{t('局域网访问方式','LAN access methods')}}</legend><label><input v-model="samba" type="checkbox"/><span><strong>Samba / SMB</strong><small>Windows、macOS、电视与文件管理器</small></span></label><label><input v-model="webdav" type="checkbox"/><span><strong>WebDAV</strong><small>{{t('浏览器、移动端和支持 WebDAV 的应用','Browsers, mobile devices and WebDAV apps')}}</small></span></label></fieldset>
        <p v-if="shareProblem" class="wizard-warning" role="alert">{{shareProblem}}</p>
        <div class="wizard-actions"><button type="button" class="qs-share-secondary" @click="step=0">{{t('上一步','Back')}}</button><button type="button" class="qs-share-primary" :disabled="!!shareProblem" @click="step=2">{{t('下一步：访问用户','Next: user')}}</button></div>
      </section>

      <section v-else-if="step===2" class="wizard-stage">
        <header><h3>{{t('选择或创建共享用户','Choose or create a share user')}}</h3><p>{{t('SMB 与 WebDAV 共用此账号，不是系统管理员账号。','SMB and WebDAV share this account; it is not a system administrator.')}}</p></header>
        <div class="identity-tabs"><button :class="{'qs-share-identity-current':!creatingUser}" @click="creatingUser=false">{{t('使用已有用户','Existing user')}}</button><button :class="{'qs-share-identity-current':creatingUser}" @click="creatingUser=true">＋ {{t('创建新用户','Create user')}}</button></div>
        <div v-if="!creatingUser&&users.length" class="existing-users">
          <button v-for="user in users" :key="user.name" :class="{'qs-share-user-selected':selectedUser===user.name}" @click="selectedUser=user.name"><span>{{user.name[0].toUpperCase()}}</span><strong>{{user.name}}</strong><small>{{user.note}}</small><i>{{selectedUser===user.name?'✓':''}}</i></button>
        </div>
        <div v-else-if="!creatingUser" class="wizard-empty"><strong>{{t('还没有共享用户','No share users yet')}}</strong><p>{{t('先创建一个共享用户，再为目录分配访问权限。','Create a share user before assigning folder access.')}}</p><button type="button" @click="creatingUser=true">＋ {{t('创建共享用户','Create share user')}}</button></div>
        <div v-else class="user-form" data-share-user-form>
          <label class="field-label">{{t('用户名','Username')}}<input v-model.trim="userName" aria-label="用户名" placeholder="xiaoming"/><small>{{t('小写字母开头，可用数字、_、-；不能使用 root','Start with a lowercase letter; digits, _ and - are allowed; root is reserved')}}</small></label>
          <div class="password-fields">
            <label class="field-label">{{t('密码','Password')}}<input v-model="password" aria-label="密码" type="password" autocomplete="new-password" maxlength="15"/></label>
            <label class="field-label">{{t('确认密码','Confirm password')}}<input v-model="confirmPassword" aria-label="确认密码" type="password" autocomplete="new-password" maxlength="15"/></label>
            <small>{{t('密码为 4–15 个字符','Use 4–15 characters for the password')}}</small>
          </div>
        </div>
        <fieldset class="permission-field"><legend>{{t('对此目录的权限','Permission for this folder')}}</legend><label><input v-model="permission" type="radio" value="rw" :disabled="!!selected?.readOnly"/><span><strong>{{t('可读写','Read/write')}}</strong><small>{{t('可以查看、新建、修改和删除文件','View, add, change and delete files')}}</small></span></label><label><input v-model="permission" type="radio" value="ro"/><span><strong>{{t('只读','Read only')}}</strong><small>{{t('只能查看和下载文件','View and download only')}}</small></span></label></fieldset>
        <p v-if="selected?.readOnly" class="wizard-warning">{{t('该分区当前为只读，向导已将用户权限限制为只读。','This partition is read-only, so user access is limited to read-only.')}}</p>
        <p v-if="userProblem&&(userName||password||confirmPassword||!creatingUser)" class="wizard-validation" role="alert">{{userProblem}}</p>
        <div class="wizard-actions"><button type="button" class="qs-share-secondary" @click="step=1">{{t('上一步','Back')}}</button><button type="button" class="qs-share-primary" :disabled="!!userProblem" @click="step=3">{{t('下一步：核对','Next: review')}}</button></div>
      </section>

      <section v-else-if="step===3" class="wizard-stage review-stage" :aria-busy="submitting">
        <header><h3>{{t('确认局域网共享','Confirm LAN sharing')}}</h3><p>{{t('将创建共享目录、用户和权限，不更改磁盘格式。','This creates the share, user and permissions without changing the disk format.')}}</p></header>
        <dl><dt>{{t('磁盘位置','Disk location')}}</dt><dd>{{selected?.diskLabel}} / {{selected?.partLabel}}</dd><dt>{{t('共享目录','Shared folder')}}</dt><dd><span class="qs-share-path">{{sharePath}}</span></dd><dt>{{t('共享名称','Share name')}}</dt><dd>{{shareName}}</dd><dt>{{t('访问方式','Access methods')}}</dt><dd>{{[samba?'SMB':'',webdav?'WebDAV':''].filter(Boolean).join(' + ')}}</dd><dt>{{t('共享用户','Share user')}}</dt><dd>{{finalUser}} · {{permission==='rw'?t('可读写','Read/write'):t('只读','Read only')}}</dd><dt>{{t('磁盘处理','Disk handling')}}</dt><dd>{{t('保留现有文件系统，不格式化','Keep existing file system; no formatting')}}</dd></dl>
        <label class="confirm-line"><input v-model="confirmed" type="checkbox"/>{{t('我已核对共享目录、用户与权限。','I have reviewed the folder, user and permissions.')}}</label>
        <p v-if="submitError" class="wizard-warning" role="alert">{{submitError}}</p>
        <div class="wizard-actions"><button type="button" class="qs-share-secondary" :disabled="submitting" @click="step=2">{{t('上一步','Back')}}</button><button type="button" class="qs-share-primary" :disabled="!confirmed||submitting" @click="finish">{{submitting?t('创建中…','Creating…'):t('创建局域网共享','Create LAN share')}}</button></div>
      </section>

      <section v-else class="wizard-stage result-stage" data-share-wizard-result>
        <span class="success-mark">✓</span><h3>{{t('局域网共享已创建','LAN share created')}}</h3><p><strong>{{shareName}}</strong> {{t('已使用统一用户和权限同时配置到所选协议。','now uses the same user and permission across the selected protocols.')}}</p>
        <div class="access-addresses"><label v-if="samba"><span>SMB</span><span class="qs-share-path">\\{{accessHost}}\{{shareName}}</span></label><label v-if="webdav"><span>WebDAV</span><span class="qs-share-path">http://{{accessHost}}:{{webdavPort}}/{{shareName}}</span></label><small>{{t('登录用户','Sign in as')}}：{{finalUser}} · {{permission==='rw'?t('可读写','Read/write'):t('只读','Read only')}}</small></div>
        <p v-if="!accessReady" class="wizard-warning" role="status">{{t('共享配置已保存。请先在“连接与服务”启用文件共享和所选协议，再使用上面的地址访问。','Share saved. Enable file sharing and the selected protocols in Connections and service before using these addresses.')}}</p>
        <div class="wizard-actions"><button type="button" class="qs-share-secondary" @click="accessReady?manage():openServiceSettings()">{{accessReady?t('查看全部共享','View all shares'):t('前往开启服务','Enable service')}}</button><button type="button" class="qs-share-primary" @click="$emit('close')">{{t('完成','Done')}}</button></div>
      </section>
    </div>
  </NetworkWidgetDialog>
</template>

<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import NetworkWidgetDialog from './NetworkWidgetDialog.vue'
import {diskReadIssue,filesystem,isUnallocated,partitionRestriction} from './homeStorageSafety'
import {hasPending} from './homeStorageSession'

type LocationState='ready'|'mount'|'format'|'advanced'|'blocked'
type Location={id:string;diskId:string;diskName:string;diskLabel:string;partId:string;partName:string;partLabel:string;mountPoint:string;fs:string;readOnly:boolean;state:LocationState;message:string;actionLabel:string}
type WizardUser={name:string;note:string}
type ExistingShare={id?:string;name:string;path:string}
type CreatedShare={name:string;path:string;samba:boolean;webdav:boolean;user:string;permission:'rw'|'ro';newUser?:{name:string;comment:string;password:string}}
const props=withDefaults(defineProps<{disks:any[];submit:(payload:CreatedShare)=>Promise<void>;runtime:{enabled:boolean;samba:boolean;webdav:boolean};seedPath?:string;users?:WizardUser[];shares?:ExistingShare[];accessHost?:string;webdavPort?:number;simulateWriteFailure?:boolean}>(),{users:()=>[],shares:()=>[],accessHost:'quickstart.local',webdavPort:8888,simulateWriteFailure:false})
const emit=defineEmits<{(e:'close'):void}>()
const route=useRoute(),router=useRouter(),english=window.vue_lang==='en',t=(zh:string,en:string)=>english?en:zh
const steps=computed(()=>[t('位置','Location'),t('目录与协议','Folder & protocols'),t('访问用户','User'),t('核对','Review')])
const step=ref(0),selected=ref<Location|null>(null),folder=ref(''),shareName=ref('family-files'),samba=ref(true),webdav=ref(true)
const creatingUser=ref(!props.users.length),selectedUser=ref(props.users[0]?.name||''),userName=ref(''),password=ref(''),confirmPassword=ref(''),permission=ref<'rw'|'ro'>('rw'),confirmed=ref(false)
const submitError=ref(''),submitting=ref(false)
const users=computed(()=>props.users)
const accessHost=computed(()=>props.accessHost),webdavPort=computed(()=>props.webdavPort)
const accessReady=computed(()=>props.runtime.enabled&&(!samba.value||props.runtime.samba)&&(!webdav.value||props.runtime.webdav))

function blockedReason(disk:any,part:any){
  const issue=diskReadIssue(disk);if(issue)return issue
  if(hasPending(disk.name))return t('已有待执行磁盘操作，请先核对','A disk operation is pending review')
  if(disk.isSystemRoot||part?.isSystemRoot||part?.protected)return t('系统或受保护分区不能用于此快捷向导','System or protected partitions are excluded')
  if(part?.owner)return t(`由 ${part.owner} 管理，请到对应模块调整`,`Managed by ${part.owner}`)
  if(filesystem(part)==='swap')return t('交换分区不能共享文件','Swap partitions cannot share files')
  if(part?.errorInfo)return part.errorInfo
  return ''
}
const locations=computed<Location[]>(()=>props.disks.flatMap(disk=>{
  const label=String(disk.name||'disk').toUpperCase(),parts=disk.childrens||[],issue=blockedReason(disk,null)
  if(!parts.length){
    const state:LocationState=issue?'blocked':'format'
    return [{id:`${disk.name}:free`,diskId:disk.id||disk.name,diskName:disk.name,diskLabel:label,partId:'',partName:'',partLabel:t('未分配空间','Unallocated space'),mountPoint:'',fs:'',readOnly:false,state,message:issue||t('需要先创建普通文件分区并挂载','Create and mount a normal file partition first'),actionLabel:t('先创建文件分区','Prepare disk first')}]
  }
  return parts.map((part:any)=>{
    const fs=filesystem(part),blocked=blockedReason(disk,part),mountPoint=String(part.mountPoint||''),unallocated=isUnallocated(part)
    let state:LocationState='ready',message=t('已有文件系统，可直接创建共享','File system ready for sharing'),actionLabel=''
    if(blocked){state='blocked';message=blocked}
    else if(unallocated){state='advanced';message=t('该分区需要先在磁盘管理中格式化','Format this partition in Disk Management first');actionLabel=t('前往磁盘管理','Open Disk Management')}
    else if(!mountPoint){state='mount';message=t('保留现有文件，先安全挂载','Keep existing files and mount safely first');actionLabel=t('先安全挂载','Mount safely first')}
    return {id:`${disk.name}:${part.name||part.path}`,diskId:disk.id||disk.name,diskName:disk.name,diskLabel:label,partId:part.id||part.name||part.path,partName:part.name||part.path,partLabel:part.name||part.path,mountPoint,fs,readOnly:Boolean(part.isReadOnly),state,message,actionLabel}
  })
}))
const readyLocations=computed(()=>locations.value.filter(row=>row.state==='ready'))
const preparationLocations=computed(()=>locations.value.filter(row=>['mount','format','advanced'].includes(row.state)))
const blockedLocations=computed(()=>locations.value.filter(row=>row.state==='blocked'))
const sharePath=computed(()=>`${selected.value?.mountPoint||''}${folder.value?'/'+folder.value.replace(/^\/+|\/+$/g,''):''}`)
const shareProblem=computed(()=>{
  if(!selected.value)return t('请选择共享位置','Choose a location')
  if(!/^[a-z][a-z0-9_-]{0,14}$/.test(shareName.value))return t('共享名称格式不正确','Share name format is invalid')
  if(props.shares.some(share=>share.name.toLowerCase()===shareName.value.toLowerCase()&&share.path!==sharePath.value))return t('该共享名称已用于其他目录','This share name is already used for another folder')
  if(folder.value&&(folder.value.includes('..')||!/^[A-Za-z0-9._\-/\u4e00-\u9fff]+$/.test(folder.value)))return t('子目录不能包含 .. 或特殊符号','Folder contains unsupported characters')
  if(!samba.value&&!webdav.value)return t('请至少选择一种访问方式','Choose at least one access method')
  return ''
})
const finalUser=computed(()=>creatingUser.value?userName.value:selectedUser.value)
const userProblem=computed(()=>{
  if(!creatingUser.value)return selectedUser.value?'':t('请选择已有用户','Choose an existing user')
  if(!/^[a-z][a-z0-9_-]*$/.test(userName.value)||userName.value==='root')return t('用户名格式不正确','Username format is invalid')
  if(password.value.length<4)return t('密码至少需要 4 个字符','Password must have at least 4 characters')
  if(password.value.length>15)return t('密码最多允许 15 个字符','Password must contain at most 15 characters')
  if(password.value!==confirmPassword.value)return t('两次输入的密码不一致','Passwords do not match')
  return ''
})
watch(()=>selected.value?.readOnly,value=>{if(value)permission.value='ro'})
function selectLocation(row:Location){selected.value=row;if(row.readOnly)permission.value='ro'}
function prepare(row:Location){
  const part=row.partId||row.partName||`${row.diskName}-free`
  const operation=row.state==='mount'?'mount':row.state==='advanced'?'adjust':'create'
  emit('close')
  void router.push({path:'/storage',query:{...route.query,tab:'disks',disk:row.diskId,part,resume:'sharing',operation}})
}
function openStorageOverview(){emit('close');void router.push({path:'/storage',query:{...route.query,tab:'disks',resume:'sharing'}})}
async function finish(){
 if(submitting.value)return
 if(props.simulateWriteFailure){submitError.value=t('创建失败，没有修改共享、用户或磁盘，请检查文件共享服务后重试。','Creation failed. No share, user or disk was changed. Check the file sharing service and retry.');return}
 submitting.value=true;submitError.value=''
 try{await props.submit({name:shareName.value,path:sharePath.value,samba:samba.value,webdav:webdav.value,user:finalUser.value,permission:permission.value,...(creatingUser.value?{newUser:{name:userName.value,comment:t('共享用户','Share user'),password:password.value}}:{})});step.value=4}
 catch(error){submitError.value=error instanceof Error?error.message:String(error)}
 finally{submitting.value=false}
}
function manage(){emit('close');void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list'}})}
function openServiceSettings(){emit('close');void router.push({path:'/filesharing',query:{...route.query,variant:'sharing-list',tab:'settings'}})}
function seed(){if(!props.seedPath)return;const row=locations.value.find(item=>item.mountPoint===props.seedPath);if(row){selectLocation(row);step.value=1}}
seed();watch(()=>props.disks,seed,{deep:true})
</script>

<style scoped>
.home-share-wizard{width:100%;min-width:0;color:var(--c-text,#334155);font:14px/1.5 Arial,"Microsoft YaHei",sans-serif}.home-share-wizard header{color:inherit}.home-share-wizard header::after{content:none!important;display:none!important}.home-share-wizard h3{padding:0;border:0;background:none;box-shadow:none;color:inherit;font-weight:650;line-height:1.4!important}.share-steps{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:0;margin:0 0 20px;padding:0;list-style:none}.share-steps li{position:relative;display:flex;min-width:0;align-items:center;gap:8px;color:var(--c-muted,#6a7280);font-size:12px}.share-steps li:not(:last-child):after{content:"";height:1px;min-width:8px;flex:1;background:var(--c-line,#dce1e8)}.share-steps b{width:26px;height:26px;display:grid;flex:0 0 auto;place-items:center;border:1px solid currentColor;border-radius:50%;font-size:12px}.share-steps li.qs-share-step-current{color:var(--c-accent,#596be1)}.share-steps li.qs-share-step-complete{color:var(--c-muted,#6a7280)}.share-steps li.qs-share-step-current b{background:var(--c-accent,#596be1);color:#fff}.share-steps li.qs-share-step-complete b{border-color:var(--c-line,#dce1e8);background:var(--c-soft,#f4f6f9);color:var(--c-muted,#6a7280)}.wizard-stage{min-width:0}.wizard-stage>header{margin-bottom:15px}.wizard-stage h3{margin:3px 0 5px;font-size:18px;line-height:1.4}.wizard-stage header p{margin:0;color:var(--c-muted,#6a7280);font-size:13px}.location-list{display:grid;gap:8px}.location-row{border:1px solid var(--c-line,#dce1e8);border-radius:6px;background:var(--c-panel,#fff)}.location-row.qs-share-location-selected{border-color:var(--c-accent,#596be1)}.location-row.qs-share-location-blocked{opacity:.64}.location-choice{width:100%;display:grid;grid-template-columns:36px minmax(0,1fr) auto;align-items:center;gap:11px;padding:11px 12px;border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer}.location-choice.static{cursor:default}.location-choice>span:nth-child(2){display:flex;min-width:0;flex-direction:column}.qs-share-path{display:block;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;background:transparent!important;border:0!important;padding:0!important;color:var(--c-muted,#6a7280);font:12px/1.4 Arial,"Microsoft YaHei",sans-serif;box-shadow:none!important}.location-choice .qs-share-path{color:var(--c-muted,#6a7280)}.location-choice small{color:var(--c-muted,#6a7280);font-size:12px}.location-choice>button{min-height:36px;padding:6px 10px;border:1px solid var(--c-line,#dce1e8);border-radius:4px;background:transparent;color:var(--c-text,#334155);font:inherit;cursor:pointer}.location-choice>b{color:var(--c-muted);font-size:12px}.disk-glyph{width:34px;height:34px;display:grid;place-items:center;border-radius:6px;background:var(--c-soft,#f4f6f9);color:var(--c-muted,#6a7280);font-size:18px}.selected-location{display:grid;grid-template-columns:34px minmax(0,1fr) auto;gap:11px;align-items:center;padding:11px 12px;border:1px solid var(--c-line);border-radius:6px;background:var(--c-soft)}.selected-location>div{display:flex;min-width:0;flex-direction:column}.selected-location button{border:0;background:none;color:var(--c-accent);font:inherit;cursor:pointer}.field-label{display:grid;gap:6px;margin:14px 0;font-weight:600}.field-label small{color:var(--c-muted);font-size:12px;font-weight:400}.field-label>input,.path-composer{min-height:40px;width:100%;box-sizing:border-box;border:1px solid var(--c-line,#ccd3dd);border-radius:4px;background:var(--c-panel,#fff);color:inherit}.field-label>input{padding:8px 10px;font:inherit}.path-composer{display:flex;align-items:center;padding-left:10px}.path-composer .qs-share-path{flex:none;max-width:48%;color:var(--c-muted)}.path-composer input{min-width:0;flex:1;height:38px;border:0;outline:0;background:transparent;color:inherit;font:inherit}.wizard-stage fieldset{display:grid;grid-template-columns:1fr 1fr;gap:8px;margin:14px 0;padding:12px;border:1px solid var(--c-line);border-radius:6px}.wizard-stage fieldset label{display:flex;align-items:flex-start;gap:8px;padding:9px;border-radius:5px;background:var(--c-soft)}.wizard-stage fieldset label span{display:flex;flex-direction:column}.wizard-stage fieldset small{color:var(--c-muted);font-size:12px}.identity-tabs{display:flex;margin-bottom:12px;border-bottom:1px solid var(--c-line)}.identity-tabs button{padding:9px 13px;border:0;border-bottom:2px solid transparent;background:none;color:var(--c-muted);font:inherit;cursor:pointer}.identity-tabs button.qs-share-identity-current{border-bottom-color:var(--c-accent);color:var(--c-accent)}.existing-users{display:grid;grid-template-columns:1fr 1fr;gap:8px}.existing-users button{display:grid;grid-template-columns:34px 1fr auto;gap:3px 9px;align-items:center;padding:10px;border:1px solid var(--c-line);border-radius:6px;background:var(--c-panel);color:inherit;font:inherit;text-align:left}.existing-users button>span{grid-row:1/3;width:32px;height:32px;display:grid;place-items:center;border-radius:50%;background:#e9edff;color:#5365d8}.existing-users button small{color:var(--c-muted);font-size:12px}.existing-users button i{grid-column:3;grid-row:1/3;color:var(--c-accent)}.existing-users button.qs-share-user-selected{border-color:var(--c-accent);box-shadow:inset 0 0 0 1px var(--c-accent)}.user-form{display:block}.permission-field{margin-top:16px!important;padding:0!important;border:0!important}.wizard-warning{padding:9px 11px;border-radius:5px;background:#fff5df;color:#8b5b13}.wizard-actions{display:flex;justify-content:flex-end;gap:10px;margin-top:18px}.wizard-actions button{min-width:100px;min-height:38px;padding:7px 14px;border:1px solid var(--btn-border-color,var(--c-line));border-radius:4px;background:var(--c-panel);color:inherit;font:inherit;cursor:pointer}.wizard-actions button.qs-share-primary{border-color:var(--c-accent);background:var(--c-accent);color:#fff}.wizard-actions button:disabled{opacity:.45;cursor:not-allowed}.review-stage dl{display:grid;grid-template-columns:110px 1fr;gap:10px;margin:0;padding:15px;border-radius:6px;background:var(--c-soft)}.review-stage dt{color:var(--c-muted)}.review-stage dd{min-width:0;margin:0;overflow-wrap:anywhere}.confirm-line{display:flex;align-items:center;gap:8px;margin-top:15px}.result-stage{text-align:center}.success-mark{width:48px;height:48px;display:grid;margin:auto;place-items:center;border-radius:50%;background:#dcfce7;color:#16844c;font-size:24px}.result-stage h3{margin-top:12px}.access-addresses{display:grid;gap:8px;margin-top:18px;padding:14px;border-radius:6px;background:var(--c-soft);text-align:left}.access-addresses label{display:grid;grid-template-columns:70px minmax(0,1fr);gap:8px}.access-addresses small{color:var(--c-muted)}
.home-share-wizard{font-family:var(--home-font-family,Arial,"Microsoft YaHei",sans-serif)}
.wizard-empty{display:grid;justify-items:center;gap:8px;padding:24px;border:1px dashed var(--c-line);border-radius:6px;background:var(--c-soft);text-align:center}.wizard-empty p{margin:0;color:var(--c-muted);font-size:12px}.wizard-empty button{min-height:36px;padding:6px 11px;border:1px solid var(--c-accent);border-radius:4px;background:var(--c-panel);color:var(--c-accent);font:inherit;cursor:pointer}
.location-list{max-height:330px;overflow-y:auto;overflow-x:hidden;scrollbar-gutter:stable}.location-row{min-width:0}.location-choice{min-width:0;box-sizing:border-box}.location-choice.static{min-width:0}.location-choice>span:nth-child(2){overflow:hidden}.location-choice>b{max-width:100px;text-align:right;white-space:normal}
.location-list{scrollbar-gutter:auto}.location-choice{box-sizing:border-box}
.location-groups{max-height:320px;display:grid;gap:14px;overflow-y:auto;overflow-x:hidden;padding-right:3px;scrollbar-gutter:auto}.location-group{display:grid;gap:8px}.location-group-heading{display:flex;align-items:center;gap:10px;padding:0 2px}.location-group-heading>span{display:flex;min-width:0;flex:1;flex-direction:column}.location-group-heading strong{font-size:14px}.location-group-heading small{color:var(--c-muted,#6a7280);font-size:12px}.location-group-heading>b,.blocked-locations summary>b{min-width:22px;box-sizing:border-box;padding:2px 7px;border-radius:11px;background:var(--c-soft,#f4f6f9);color:var(--c-muted,#6a7280);font-size:11px;text-align:center}.location-groups .location-list{max-height:none;overflow:visible}.choice-mark{width:21px;height:21px;display:grid;place-items:center;border:1px solid var(--c-line,#dce1e8);border-radius:50%;color:#fff;font-size:11px;font-style:normal}.location-row.qs-share-location-selected .choice-mark{border-color:var(--c-accent,#596be1);background:var(--c-accent,#596be1)}.blocked-locations{border-top:1px solid var(--c-line,#dce1e8);padding-top:10px}.blocked-locations summary{display:grid;grid-template-columns:auto auto 1fr;align-items:center;gap:8px;color:var(--c-muted,#6a7280);cursor:pointer;font-size:12px;list-style-position:outside}.blocked-locations summary small{text-align:right}.blocked-location-list{display:grid;gap:6px;margin:9px 0 0 13px}.blocked-location-list>div{display:flex;align-items:center;justify-content:space-between;gap:10px;padding:8px 10px;border-radius:5px;background:var(--c-soft,#f4f6f9)}.blocked-location-list span{display:flex;min-width:0;flex-direction:column}.blocked-location-list strong{font-size:13px}.blocked-location-list small{color:var(--c-muted,#6a7280);font-size:12px}.blocked-location-list>div>b{flex:none;color:var(--c-muted,#6a7280);font-size:12px}.no-share-location{display:grid;justify-items:center;gap:8px;padding:24px 18px;border:1px dashed var(--c-line,#dce1e8);border-radius:6px;background:var(--c-soft,#f4f6f9);text-align:center}.no-share-location p{max-width:420px;margin:0;color:var(--c-muted,#6a7280);font-size:12px}.no-share-location>button{min-height:36px;padding:6px 10px;border:1px solid var(--c-accent,#596be1);border-radius:4px;background:var(--c-panel,#fff);color:var(--c-accent,#596be1);font:inherit;cursor:pointer}
@media(max-width:620px){.share-steps span{display:none}.location-groups{max-height:44vh}.location-choice.static{grid-template-columns:32px minmax(0,1fr)}.location-choice.static>button{grid-column:2;justify-self:start;max-width:none;text-align:left}.blocked-locations summary{grid-template-columns:auto auto}.blocked-locations summary small{grid-column:1/-1;text-align:left}.wizard-stage fieldset,.existing-users{grid-template-columns:1fr}.review-stage dl{grid-template-columns:88px 1fr}.wizard-actions button{flex:1}.access-addresses label{grid-template-columns:58px minmax(0,1fr)}}

/* One accent identifies the active step or selection; storage details stay neutral. */

/* Both password controls share a row; the hint belongs to the row, not one field. */
.user-form>.field-label{margin:0 0 16px}
.password-fields{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:5px 12px}
.password-fields .field-label{display:flex;min-width:0;flex-direction:column;gap:6px;margin:0}
.password-fields input{width:100%;min-width:0;height:40px}
.password-fields>small{grid-column:1/-1;color:var(--c-muted,#6a7280);font-size:12px}
.wizard-validation{margin:10px 0 0;color:#a34545;font-size:12px}
.permission-field label{border:1px solid var(--c-line,#dce1e8);background:var(--c-panel,#fff)!important}
.permission-field label:has(input:checked){border-color:#aeb8c8}
@media(max-width:620px){.password-fields{grid-template-columns:1fr}}
</style>
