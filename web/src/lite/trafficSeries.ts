export function trafficSeries(input: unknown, field: 'downloadSpeed' | 'uploadSpeed'): string {
  if (!Array.isArray(input)) return ''
  const values = input.slice(-60).map(value => value?.[field]).filter(value => typeof value === 'number' && Number.isFinite(value) && value >= 0) as number[]
  const scale = Math.max(1, ...values)
  return values.map((value,index)=>`${index*300/Math.max(1,values.length-1)},${50-value*48/scale}`).join(' ')
}
