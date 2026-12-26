export function terminalDestination(hostname:string, config?:{ssl?:boolean;port?:number}){
 return `${config?.ssl?'https':'http'}://${hostname}:${config?.port||7681}/`
}
