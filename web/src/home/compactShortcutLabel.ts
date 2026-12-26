// Historical names help discovery in the full catalogue, but crowd the
// compact home shortcuts. Keep the original title for search and accessibility.
export function compactShortcutLabel(title:string){
 return title.replace(/\s*[（(](?:原iStore增强|formerly\s+iStore\s+Enhance)[）)]\s*$/iu,'').trim()||title
}
