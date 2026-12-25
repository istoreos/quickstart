export type LightHostMode='checking'|'unknown'|'direct'|'reserve'|'existing'

interface LightHostFacts {
 installed:boolean
 loading:boolean
 failed:boolean
 toolsReady:boolean
 status?:{ready:boolean;canPlan:boolean;state:{phase:string;pool?:unknown}|null}
}

export function lightHostMode(facts:LightHostFacts):LightHostMode {
 if(facts.status?.state?.pool)return'existing'
 if(!facts.installed)return'reserve'
 if(facts.loading)return'checking'
 if(facts.failed)return'unknown'
 if(!facts.status)return'checking'
 if(facts.toolsReady&&facts.status.ready&&facts.status.canPlan&&facts.status.state?.phase==='active')return'direct'
 return'reserve'
}

export function lightHostPurpose(mode:LightHostMode):'host'|'host-reserve'|undefined {
 return mode==='direct'?'host':mode==='reserve'?'host-reserve':undefined
}
