export const isRAIDDisk=(disk:NasDiskModel)=>/^\/dev\/md/.test(disk.path||'')

export function storageEditorURL(base:string,disk:NasDiskModel,part?:MountPoint|null):string{
 const query=new URLSearchParams({tab:'disks',adjust:'1'})
 if(disk.path?.startsWith('/dev/'))query.set('resource',disk.path)
 // Legacy free-space rows do not identify an exact kernel range. Let the
 // editor show the full layout and require an explicit ordinary system scope.
 if(part?.path?.startsWith('/dev/')&&part.path!==disk.path)query.set('part',part.path)
 return(base||'/cgi-bin/luci/admin/quickstart').replace(/\/$/,'')+'/storage?'+query
}
export function openStorageEditor(disk:NasDiskModel,part?:MountPoint|null){
 // Leaving the legacy nested wizard also removes its detached modal apps.
 // The existing NAS "use original filesystem" path remains in that wizard.
 window.location.assign(storageEditorURL(window.vue_base||'/cgi-bin/luci/admin/quickstart',disk,part))
}
