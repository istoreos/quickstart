export interface StorageTaskStep { name: string; state: string; error?: string; commandsSucceeded?:number }
export interface StorageTask {
  id: string; state: string; createdAt: string; updatedAt: string; error?: string
  observedTopology?: string
  plan: { request: { action: string; parameters?:unknown }; check: { resources: { id: string; name: string; currentPath: string }[] } }
  steps: StorageTaskStep[]
}
// Task targets for Loop actions are the carrier (for locking), while the user
// operated on an image. Read only a validated label; parameters grant no authority.
export function loopTaskLabel(task:StorageTask):{action:string;name:string}|undefined{
 if(task.plan.request.action!=='loop-image')return
 const p=task.plan.request.parameters
 if(!p||typeof p!=='object'||!('action'in p)||typeof p.action!=='string'||!('image'in p)||!p.image||typeof p.image!=='object'||!('name'in p.image)||typeof p.image.name!=='string')return
 const action=({create:'新建虚拟磁盘',import:'关联已有镜像',attach:'重新关联镜像',detach:'解除设备关联',forget:'移除镜像登记',delete:'删除自建镜像'} as Record<string,string>)[p.action]
 if(action&&p.image.name)return {action,name:p.image.name}
}
const states = new Set(['queued','running','awaiting-reboot','succeeded','failed','interrupted'])
const stepStates = new Set(['pending','running','waiting','succeeded','failed','not-run','unknown'])
export function decodeTasks(raw: unknown): StorageTask[] {
  if (!Array.isArray(raw) || raw.length > 512) throw new Error('任务记录格式无效')
  const ids = new Set<string>()
  for (const task of raw) {
    if (!task || typeof task !== 'object' || typeof task.id !== 'string' || !/^[a-f0-9]{64}$/.test(task.id) || ids.has(task.id)
      || !states.has(task.state) || typeof task.createdAt !== 'string' || typeof task.updatedAt !== 'string'
      || !Number.isFinite(Date.parse(task.createdAt)) || !Number.isFinite(Date.parse(task.updatedAt))
      || (task.error !== undefined && typeof task.error !== 'string')
      || (task.observedTopology !== undefined && typeof task.observedTopology !== 'string')
      || !task.plan?.request || typeof task.plan.request.action !== 'string'
      || !Array.isArray(task.plan?.check?.resources) || task.plan.check.resources.length > 32
      || task.plan.check.resources.some((r: unknown) => !r || typeof r !== 'object' || !('id' in r) || typeof r.id !== 'string'
        || !('name' in r) || typeof r.name !== 'string' || !('currentPath' in r) || typeof r.currentPath !== 'string')
      || !Array.isArray(task.steps) || task.steps.length > 512
      || task.steps.some((s: StorageTaskStep) => !s || typeof s.name !== 'string' || !stepStates.has(s.state) || (s.commandsSucceeded!==undefined&&(!Number.isSafeInteger(s.commandsSucceeded)||s.commandsSucceeded<0)) || (s.error !== undefined && typeof s.error !== 'string'))) {
      throw new Error('任务记录格式无效，保留上次可信结果')
    }
    ids.add(task.id)
  }
  return raw
}
export function taskStateName(state: string): string {
  return ({queued:'等待执行',running:'执行中','awaiting-reboot':'等待重启核实',waiting:'等待重启核实',succeeded:'执行完成',failed:'执行失败',interrupted:'中断，待核对',pending:'未开始','not-run':'未执行',unknown:'结果未知'} as Record<string,string>)[state] || state
}
