// DESIGN ONLY: overlapping storage drawers can unmount in either order.
// Each owner releases once; only the final release restores the original style.
const owners=new Set<symbol>()
let saved:{style:CSSStyleDeclaration;value:string;priority:string}|undefined
export function lockStoragePageScroll(){
 const token=Symbol('storage-overlay')
 if(!owners.size){
  const style=document.body.style
  saved={style,value:style.getPropertyValue('overflow'),priority:style.getPropertyPriority('overflow')}
  style.setProperty('overflow','hidden')
 }
 owners.add(token)
 return ()=>{
  if(!owners.delete(token)||owners.size||!saved)return
  const {style,value,priority}=saved
  saved=undefined
  if(value)style.setProperty('overflow',value,priority)
  else style.removeProperty('overflow')
 }
}
