// DESIGN ONLY: one source of truth for the homepage and file-sharing preview.
export type PreviewPermission='rw'|'ro'|'none'
export type PreviewShare={id:string;name:string;path:string;samba:boolean;webdav:boolean;guest:PreviewPermission;permissions:Record<string,PreviewPermission>}
export type PreviewUser={id:string;name:string;comment:string}

export const previewSharingUsers:PreviewUser[]=[
  {id:'family',name:'family',comment:'家庭成员'},
  {id:'test',name:'test',comment:'访客测试账号'},
  {id:'backup',name:'backup',comment:'自动备份'},
]

export const previewSharingShares:PreviewShare[]=[
  {id:'share',name:'share',path:'/mnt/nvme0n1p1',samba:true,webdav:true,guest:'none',permissions:{family:'rw',test:'ro',backup:'rw'}},
  {id:'photos',name:'家庭照片',path:'/mnt/nvme0n1p1/photos',samba:true,webdav:true,guest:'ro',permissions:{family:'rw',test:'none',backup:'rw'}},
  {id:'media',name:'影音资料',path:'/mnt/nvme0n1p1/media',samba:true,webdav:false,guest:'none',permissions:{family:'ro',test:'none',backup:'none'}},
]

export function previewSharingStatus(){
  return {
    linkease:{enabel:false},
    sambas:previewSharingShares.filter(item=>item.samba).map(item=>({shareName:item.name,path:item.path})),
    webdav:{enable:true,path:previewSharingShares.find(item=>item.webdav)?.path,port:8888},
  }
}
