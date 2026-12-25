export const raidLevels = [
  {value:'jbod', minimumMembers:2, title:'JBOD（线性）', description:'合并容量，不提供数据冗余。'},
  {value:'raid0', minimumMembers:2, title:'RAID 0', description:'条带提高性能，不提供数据冗余。'},
  {value:'raid1', minimumMembers:2, title:'RAID 1', description:'镜像保存多份数据。'},
  {value:'raid5', minimumMembers:3, title:'RAID 5', description:'分布式单重奇偶校验。'},
  {value:'raid6', minimumMembers:4, title:'RAID 6', description:'分布式双重奇偶校验。'},
  {value:'raid10', minimumMembers:4, title:'RAID 10', description:'镜像与条带组合。'},
]
export const defaultRaidLevel = 'raid5'
export const raidRefreshMilliseconds = 5000

// These restrictions are the existing business policy. Keep raw state for
// decisions; translated presentation must never become the policy input.
export function memberEditReason(item:Pick<Disksinfo,'level'|'status'>):string {
  if (item.level==='raid0'||item.level==='jbod'||item.level==='linear') return '该级别沿用现有规则，不支持扩充或移除成员。'
  if (item.status.includes('degraded')) return '阵列已降级，请先恢复成员。'
  if (item.status.includes('resyncing(')) return '阵列正在同步，请等待同步结束。'
  return ''
}
export function raidStatus(item:Pick<Disksinfo,'status'|'rebuildStatus'>):string {
  const raw = item.status
  if (!raw) return '状态未知'
  if (raw.includes('degraded')) return '已降级'
  if (raw.includes('recovering') || raw.includes('recovery')) return '正在重建'
  if (raw.includes('resyncing')) return '正在初始化或同步'
  if (raw.includes('clean')) return '正常'
  return raw
}
export type RaidAction = 'create'|'add'|'remove'|'recover'|'delete'|'autofix'
export const raidActionNames:Record<RaidAction,string> = {create:'创建 RAID',add:'扩充成员',remove:'移除成员',recover:'恢复成员',delete:'删除 RAID',autofix:'扫描恢复 RAID'}
