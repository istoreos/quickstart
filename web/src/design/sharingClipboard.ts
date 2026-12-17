// LuCI can run over plain HTTP, where the modern Clipboard API is unavailable.
export async function writeSharingAddress(value:string):Promise<void>{
 if(navigator.clipboard?.writeText){
  try{await navigator.clipboard.writeText(value);return}catch{/* HTTP and browser permissions can reject this API. */}
 }
 const field=document.createElement('textarea')
 field.value=value
 field.style.position='fixed'
 field.style.opacity='0'
 document.body.append(field)
 try{field.focus();field.select();if(!document.execCommand('copy'))throw new Error('copy failed')}
 finally{field.remove()}
}
