import {normalizeInstalled} from './launcherMetadata'

// The software center owns installed app metadata. This GET never executes its
// configured/entrysh or package-management actions; missing entries stay disabled.
export const installedAppsPath='/cgi-bin/luci/admin/store/installed'
export async function readInstalledApplications(signal:AbortSignal,request:typeof fetch=fetch){
 const response=await request(installedAppsPath,{method:'GET',credentials:'same-origin',cache:'no-store',signal})
 if(!response.ok)throw new Error([401,403].includes(response.status)?'permission':'error')
 const data:unknown=await response.json()
 // LuCI jsonc encodes an empty Lua table as {} when no app metadata is installed.
 const list=data!==null&&typeof data==='object'&&!Array.isArray(data)&&Object.keys(data).length===0?[]:data
 return normalizeInstalled(list)
}
