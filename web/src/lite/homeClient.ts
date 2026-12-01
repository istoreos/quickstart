import {JobClient,type Progress} from './jobClient'
import type {Operation} from '../backend/capabilities'
import type {HomeDomain} from './homeModel'
type Kind='configure'|'import'|'recover'|'reset'
export class HomeClient extends JobClient {
  apply(domain:HomeDomain,kind:Kind,body:Record<string,unknown>,progress:(report:Progress)=>void):Promise<Progress> {
    const capability=('home.'+domain+'.'+(kind==='reset'?'recover':kind)) as Operation
    const suffix=kind==='configure'?'':kind==='reset'?'reset-damaged/':kind==='recover'?'restore/':'import/'
    return this.submit('/cgi-bin/luci/istore/rust/v1/home/'+domain+'/'+suffix,capability,body,progress)
  }
}
