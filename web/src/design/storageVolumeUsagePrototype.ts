// DESIGN ONLY: explicit owner observations, never inferred from a directory or stopped service.
import {reactive} from 'vue'
export type UsageState='not-configured'|'configured'|'not-installed'|'checking'|'unknown'|'error'|'unsupported'
export type VolumeMountPreview={path:string;verified:boolean;readOnly?:boolean}
export const volumeUsage=reactive<{docker:UsageState;sandbox:UsageState}>({docker:'unknown',sandbox:'unknown'})
export function seedVolumeUsage(scene:string){
 volumeUsage.docker=volumeUsage.sandbox=scene==='usage-complete'?'configured':scene==='usage-unknown'?'unknown':scene==='usage-missing'?'not-installed':scene==='usage-error'?'error':scene==='usage-checking'?'checking':scene==='usage-unsupported'?'unsupported':scene.startsWith('usage-')?'not-configured':'unknown'
 if(scene==='usage-docker-done')volumeUsage.docker='configured'
 if(scene==='usage-sandbox-done')volumeUsage.sandbox='configured'
}
export function usageStatus(label:string,state:UsageState){
 return ({configured:'', 'not-configured':'', 'not-installed':label+' 未安装；安装后再设置。', checking:'正在检查 '+label+' 的使用状态。',unknown:label+' 使用状态尚未核实。',error:label+' 状态读取失败，请在所属模块核对。',unsupported:label+' 当前不支持此使用方式。'} as Record<UsageState,string>)[state]
}
