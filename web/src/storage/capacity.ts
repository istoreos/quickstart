// Decimal input to exact aligned protocol bytes, shared by volume and partition forms.
export function parseAlignedCapacity(value:string,unit:'MiB'|'GiB'):string{
 if(!/^\d+(\.\d+)?$/.test(value))throw new Error('请输入有效的容量。')
 const [whole,fraction='']=value.split('.'),scale=BigInt('1'+'0'.repeat(fraction.length)),factor=unit==='GiB'?1073741824n:1048576n
 const numerator=BigInt(whole+fraction)*factor
 if(numerator%scale)throw new Error('容量必须能精确换算为整数 bytes。')
 const bytes=numerator/scale
 if(bytes<16777216n||bytes%4194304n)throw new Error('容量至少为 16 MiB，并以 4 MiB 对齐。')
 return String(bytes)
}
