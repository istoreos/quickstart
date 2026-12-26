export const appOpenPath='/cgi-bin/luci/admin/quickstart_open'

export function appOpenUrl(id:string){
 if(!/^[a-zA-Z0-9][a-zA-Z0-9_.+-]{0,127}$/.test(id))throw new Error('invalid-app')
 return `${appOpenPath}?id=${encodeURIComponent(id)}`
}
