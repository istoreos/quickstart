export type ReadState = 'fresh' | 'stale' | 'unavailable'
export type Capacity = {
  blockBytes: string | null; filesystemBytes: string | null; usedBytes: string | null
  availableBytes: string | null; metadataUsedPercent: number | null
  dataUsedPercent: number | null; vgFreeBytes: string | null; source: string; sampledAt: string
}
export type StorageResource = {
  id: string; kind: string; name: string; parents: string[]; owner: string; currentPath: string
  identity: {key: string; reliable: boolean; wwn?: string; serial?: string; uuid?: string; reasonCode?: string}
  revision: string; readState: ReadState; capacity: Capacity
  extent: {startSector: string; lengthSectors: string; logicalSectorBytes: string} | null
  consumers: {id: string; purpose: string; destination?: string}[]
  operations: {name: string; allowed: boolean; reasons: {code: string; message: string}[]}[]
  protected: boolean; readOnly: boolean; filesystem?: string; partitionTable?: string
  model?: string; transport?: string; mounts: string[]; details?: Record<string, string>
}
export type StorageSnapshot = {
  schemaVersion: 1; sampledAt: string; topologyRevision: string; capabilityRevision: string; usageRevision?: string; readState: ReadState
  sources: {id: string; readState: ReadState; lastError?: string; sampledAt: string; lastSuccessfulAt?: string}[]
  capabilities: {feature: string; state: string; reasonCode: string; message: string; nextAction?: string; sampledAt: string}[]
  resources: StorageResource[]
}

const states = new Set(['fresh', 'stale', 'unavailable'])
const decimal = (v: unknown): v is string | null => v === null || typeof v === 'string' && /^\d+$/.test(v)
const object = (value: unknown): value is Record<string, any> => !!value && typeof value === 'object' && !Array.isArray(value)
const string = (value: unknown): value is string => typeof value === 'string'
const strings = (value: unknown) => Array.isArray(value) && value.every(string)
const optionalString = (value: unknown) => value === undefined || string(value)
const percent = (value: unknown) => value === null || typeof value === 'number' && Number.isFinite(value) && value >= 0 && value <= 100
export function decodeSnapshot(value: unknown): StorageSnapshot {
  const s = value as StorageSnapshot
  if (!object(s) || s.schemaVersion !== 1 || !states.has(s.readState) || !string(s.sampledAt) || !Number.isFinite(Date.parse(s.sampledAt)) || !string(s.topologyRevision) || !string(s.capabilityRevision) || !optionalString(s.usageRevision) || !Array.isArray(s.resources) || s.resources.length > 8192 || !Array.isArray(s.capabilities) || !Array.isArray(s.sources)) throw new Error('存储接口版本或数据不完整')
  for (const c of s.capabilities) if (!object(c) || !string(c.feature) || !string(c.state) || !string(c.reasonCode) || !string(c.message) || !string(c.sampledAt) || !optionalString(c.nextAction)) throw new Error('存储能力数据不完整')
  for (const source of s.sources) if (!object(source) || !string(source.id) || !states.has(source.readState) || !string(source.sampledAt) || !optionalString(source.lastError) || !optionalString(source.lastSuccessfulAt)) throw new Error('存储采样来源数据不完整')
  decodeResources(s.resources)
  return s
}

// Review invalidation follows facts and qualifications, never sampling timestamps or live progress.
export function storageReviewKey(snapshot: StorageSnapshot | null): string {
  if (!snapshot) return ''
  return JSON.stringify([snapshot.topologyRevision, snapshot.capabilityRevision, snapshot.usageRevision, snapshot.readState,
    snapshot.sources.map(s => [s.id, s.readState]), snapshot.resources.map(r => [r.id, r.readState, r.operations])])
}

export function decodeResources(value:unknown):StorageResource[] {
 if(!Array.isArray(value)||value.length>8192)throw new Error('存储资源数据不完整')
 const resources=value as StorageResource[]
  const ids = new Set<string>()
  for (const r of resources) {
    if (!object(r) || !string(r.id) || !r.id || ids.has(r.id) || !string(r.kind) || !string(r.name) || !string(r.currentPath) || !string(r.owner) || !string(r.revision) || !strings(r.parents) || !states.has(r.readState) || !object(r.identity) || !string(r.identity.key) || typeof r.identity.reliable !== 'boolean' || !object(r.capacity) || !Array.isArray(r.operations) || !Array.isArray(r.consumers) || !strings(r.mounts) || typeof r.protected !== 'boolean' || typeof r.readOnly !== 'boolean') throw new Error('存储资源数据不完整')
    ids.add(r.id)
    for (const key of ['blockBytes', 'filesystemBytes', 'usedBytes', 'availableBytes', 'vgFreeBytes'] as const) if (!decimal(r.capacity[key])) throw new Error('存储容量数据不完整')
    for (const key of ['dataUsedPercent', 'metadataUsedPercent'] as const) if (!percent(r.capacity[key])) throw new Error('存储占用数据不完整')
    if (!string(r.capacity.source) || !string(r.capacity.sampledAt)) throw new Error('容量来源尚未确认')
    for (const op of r.operations) {
      if (!object(op) || !string(op.name) || typeof op.allowed !== 'boolean' || !Array.isArray(op.reasons)) throw new Error('操作资格尚未确认')
      for (const reason of op.reasons) if (!object(reason) || !string(reason.code) || !string(reason.message)) throw new Error('操作原因尚未确认')
    }
    for (const consumer of r.consumers) if (!object(consumer) || !string(consumer.id) || !string(consumer.purpose) || !optionalString(consumer.destination)) throw new Error('存储使用者尚未确认')
    if (r.extent !== null && (!object(r.extent) || !decimal(r.extent.startSector) || r.extent.startSector === null || !decimal(r.extent.lengthSectors) || r.extent.lengthSectors === null || !decimal(r.extent.logicalSectorBytes) || r.extent.logicalSectorBytes === null)) throw new Error('设备范围尚未确认')
    if (r.details !== undefined && (!object(r.details) || !Object.values(r.details).every(string))) throw new Error('设备详情尚未确认')
    for (const key of ['wwn', 'serial', 'uuid', 'reasonCode'] as const) if (!optionalString(r.identity[key])) throw new Error('设备身份尚未确认')
    for (const key of ['filesystem', 'partitionTable', 'model', 'transport'] as const) if (!optionalString(r[key])) throw new Error('设备信息尚未确认')
  }
 return resources
}

// Approximate display only. Write parameters always retain decimal strings.
export function capacityLabel(bytes: string | null | undefined): string {
  if (bytes == null) return '未知'
  const n = Number(bytes)
  if (!Number.isFinite(n)) return '未知'
  if (n >= 1024 ** 4) return `${Number((n / 1024 ** 4).toFixed(2))} TiB`
  if (n >= 1024 ** 3) return `${Number((n / 1024 ** 3).toFixed(2))} GiB`
  return `${Number((n / 1024 ** 2).toFixed(1))} MiB`
}
export const kindLabel = (kind: string) => (({disk: '硬盘', partition: '分区', 'unallocated-range': '未分配', filesystem: '文件系统', md: 'RAID 阵列', vg: '卷组', 'thin-pool': '存储池', lv: '逻辑卷'} as Record<string,string>)[kind] || '其他存储')
export const ownerLabel = (owner: string) => (({system: '系统管理', incus: 'LightHost / Incus 管理', foreign: '外来结构，未接管', unknown: '归属尚未确认'} as Record<string,string>)[owner] || '归属尚未确认')
