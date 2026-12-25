// DESIGN ONLY. Display labels do not change the existing purpose/owner values.
export function volumePurposeLabel(kind:string){
 return ({'Docker 数据卷':'Docker 数据目录','LightHost 管理卷':'LightHost 管理数据','文件卷（LVM）':'存储卷'} as Record<string,string>)[kind]||kind
}
export function volumeDisplayName(volume:{name:string;kind:string}){
 return volume.name===volume.kind?volumePurposeLabel(volume.kind):volume.name
}
