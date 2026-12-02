export type SystemWriteOperation='system.password.configure'|'system.reboot'|'system.poweroff'|'system.modules.configure'|'system.token.read'
export type SettingsKind='wan'|'pppoe'|'lan'|'dns'|'wifi'|'wifi_enable'|'dhcp'|'lease'|'finish_guide'
export type SettingsWriteOperation=`settings.${SettingsKind}.configure`|'settings.plan'|'settings.recover'
// Business support is separate from widget geometry and service installation.
export type Operation = 'audit.events.read' | 'audit.webhook.configure' | SystemWriteOperation | SettingsWriteOperation | 'settings.read' | 'system.modules.read' | 'system.version.read' | 'system.status.read' | 'network.overview.read' | 'network.ports.read' | 'network.traffic.read' | 'storage.mounts.read' | 'devices.observed.read' | 'apps.catalog.read' | 'home.layout.read' | 'home.launcher.read' | 'home.layout.configure' | 'home.launcher.configure' | 'home.layout.import' | 'home.launcher.import' | 'home.layout.recover' | 'home.launcher.recover' | 'home.jobs.read' | 'downloads.status.read' | 'downloads.partitions.read' | 'downloads.aria2.configure' | 'downloads.qbittorrent.configure' | 'downloads.transmission.configure' | 'downloads.aria2.recover' | 'downloads.qbittorrent.recover' | 'downloads.transmission.recover'
export const capabilityPath = '/cgi-bin/luci/istore/system/capabilities/'
export type ReadOperation = Exclude<Operation, 'audit.webhook.configure' | SystemWriteOperation | SettingsWriteOperation | 'home.layout.configure' | 'home.launcher.configure' | 'home.layout.import' | 'home.launcher.import' | 'home.layout.recover' | 'home.launcher.recover' | 'home.jobs.read' | 'downloads.aria2.configure' | 'downloads.qbittorrent.configure' | 'downloads.transmission.configure' | 'downloads.aria2.recover' | 'downloads.qbittorrent.recover' | 'downloads.transmission.recover'>
export const operationPaths: Record<ReadOperation, string> = {
  'audit.events.read': '/cgi-bin/luci/istore/lanctrl/v2/advanced-network/',
  'system.modules.read': '/cgi-bin/luci/istore/system/module-settings/',
  'settings.read': '/cgi-bin/luci/istore/rust/v1/settings/',
  'system.version.read': '/cgi-bin/luci/istore/u/system/version/',
  'system.status.read': '/cgi-bin/luci/istore/system/status/',
  'network.overview.read': '/cgi-bin/luci/istore/network/overview/',
  'network.ports.read': '/cgi-bin/luci/istore/network/port/list/',
  'network.traffic.read': '/cgi-bin/luci/istore/rust/v1/network/statistics/',
  'storage.mounts.read': '/cgi-bin/luci/istore/storage/mounts/',
  'devices.observed.read': '/cgi-bin/luci/istore/devices/observed/',
  'apps.catalog.read': '/cgi-bin/luci/istore/apps/installed/',
  'downloads.status.read': '/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/',
  'downloads.partitions.read': '/cgi-bin/luci/istore/rust/v1/downloads/download/partition/list/',
  'home.layout.read': '/cgi-bin/luci/istore/rust/v1/home/layout/',
  'home.launcher.read': '/cgi-bin/luci/istore/rust/v1/home/launcher/',
}
const settingsWrites:SettingsWriteOperation[]=['settings.plan','settings.recover',...(['wan','pppoe','lan','dns','wifi','wifi_enable','dhcp','lease','finish_guide'] as SettingsKind[]).map(kind=>`settings.${kind}.configure` as SettingsWriteOperation)]
const known = new Set<string>(['audit.webhook.configure','system.password.configure','system.reboot','system.poweroff','system.modules.configure','system.token.read',...settingsWrites,...Object.keys(operationPaths), 'home.layout.configure', 'home.launcher.configure', 'home.layout.import', 'home.launcher.import', 'home.layout.recover', 'home.launcher.recover', 'home.jobs.read','downloads.aria2.configure','downloads.qbittorrent.configure','downloads.transmission.configure','downloads.aria2.recover','downloads.qbittorrent.recover','downloads.transmission.recover'])
export function parseCapabilities(envelope: unknown): ReadonlySet<Operation> {
  const value = envelope as any
  if (!value || value.error || value.success !== undefined && value.success !== 0 ||
      value.result?.schemaVersion !== 1 || typeof value.result?.product !== 'string' ||
      value.result.product.length === 0 || value.result.product.length > 64 || !Array.isArray(value.result.operations) ||
      value.result.operations.length > 128 || value.result.operations.some((op: unknown) => typeof op !== 'string' || op.length > 128)) {
    throw new Error(value?.success === -1001 ? 'permission' : 'capabilities-unavailable')
  }
  return new Set(value.result.operations.filter((op: string) => known.has(op)))
}

export async function readEnvelope(path: string, signal: AbortSignal): Promise<any> {
  const response = await fetch(path, {signal, credentials: 'same-origin', cache: 'no-store'})
  if (!response.ok) throw new Error(response.status === 401 || response.status === 403 ? 'permission' : 'unavailable')
  const value = await readJsonResponse(response)
  if (!value || value.error || value.success !== undefined && value.success !== 0) throw new Error(value?.success === -1001 ? 'permission' : 'unavailable')
  return value
}

export async function readJsonResponse(response: Response): Promise<any> {
  const reader = response.body?.getReader()
  if (!reader) throw new Error('invalid-response')
  const chunks: Uint8Array[] = []; let size = 0
  try {
    for (;;) {
      const {done, value} = await reader.read()
      if (done) break
      size += value.length
      if (size > 65536) throw new Error('response-limit')
      chunks.push(value)
    }
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock() }
  const joined = new Uint8Array(size); let offset = 0
  for (const chunk of chunks) { joined.set(chunk, offset); offset += chunk.length }
  return JSON.parse(new TextDecoder('utf-8', {fatal:true}).decode(joined))
}

// The page owner holds controller + timer; changing visibility or unmounting
// invalidates the generation as well as cancelling I/O, including late replies.
export class SystemReader {
  private controller?: AbortController
  private timer?: ReturnType<typeof setTimeout>
  private generation = 0
  private closed = false
  constructor(private publish: (operation: Operation, result: Record<string, unknown>) => void,
              private failure: (reason: string, operation?: Operation) => void,
              private changed: (operations: ReadonlySet<Operation>) => void = () => {},
              private wanted: (operation: ReadOperation) => boolean = () => true) {}
  pause() { this.generation++; this.controller?.abort(); clearTimeout(this.timer) }
  close() { this.closed = true; this.pause() }
  async refresh() {
    if (this.closed) return
    this.pause(); const generation = this.generation
    const controller = new AbortController(); this.controller = controller
    const deadline = setTimeout(() => controller.abort(), 8000)
    try {
      const allowed = parseCapabilities(await readEnvelope(capabilityPath, controller.signal))
      if (this.closed || generation !== this.generation) return
      this.changed(allowed)
      for (const operation of Object.keys(operationPaths) as ReadOperation[]) {
        if (!allowed.has(operation)||!this.wanted(operation)) continue
        try {
          const response = await readEnvelope(operationPaths[operation], controller.signal)
          if (!response.result || typeof response.result !== 'object' || Array.isArray(response.result)) throw new Error('invalid-response')
          if (this.closed || generation !== this.generation) return
          this.publish(operation, response.result)
        } catch (error) {
          if (this.closed || generation !== this.generation) return
          const reason = error instanceof Error ? error.message : 'unavailable'
          if (reason === 'permission' || controller.signal.aborted) throw error
          this.failure(reason, operation)
        }
      }
    } catch (error) {
      if (!this.closed && generation === this.generation) { this.changed(new Set()); this.failure(error instanceof Error ? error.message : 'unavailable') }
    } finally {
      clearTimeout(deadline)
      if (!this.closed && generation === this.generation) this.timer = setTimeout(() => { void this.refresh() }, 5000)
    }
  }
}
