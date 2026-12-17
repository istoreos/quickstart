import {reactive} from 'vue'
import {decodeSnapshot, type StorageSnapshot} from './types'

export class StoragePermissionError extends Error {}
export async function readStorage(signal: AbortSignal, force: boolean): Promise<StorageSnapshot> {
  const response = await fetch('/cgi-bin/luci/istore/storage/v1/inventory/' + (force ? '?refresh=1' : ''), {signal, credentials: 'same-origin', cache: 'no-store'})
  if (response.status === 401 || response.status === 403) throw new StoragePermissionError('无权读取存储，请重新登录或核对权限')
  if (!response.ok) throw new Error('存储查询失败')
  const body = await response.text()
  if (body.length > 4 * 1024 * 1024) throw new Error('存储响应过大')
  const envelope = JSON.parse(body)
  if (envelope.success === -1001) throw new StoragePermissionError('存储登录已过期')
  if (envelope.error || envelope.success !== 0) throw new Error(envelope.error || '存储查询未完成')
  return decodeSnapshot(envelope.result)
}

export function createStorageQuery(load: typeof readStorage = readStorage) {
  const state = reactive({snapshot: null as StorageSnapshot | null, loading: false, updating: false, refreshing: false, error: '', readState: 'unavailable' as 'fresh' | 'stale' | 'unavailable'})
  const subscriptions = new Map<symbol, number>()
  let timer: ReturnType<typeof setTimeout> | undefined, expiry: ReturnType<typeof setTimeout> | undefined
  let pending: Promise<void> | undefined, controller: AbortController | undefined
  let generation = 0, activeForce = false, queuedForce = false, failures = 0, lastFinishedAt = -Infinity, freshUntil = 0, lastSampledAt = ''
  const visible = () => typeof document === 'undefined' || !document.hidden
  const interval = () => Math.min(...subscriptions.values())
  function expire() {
    if (state.snapshot && state.readState === 'fresh' && Date.now() >= freshUntil) {
      state.readState = 'stale'; state.error = '库存信息已过期，保留上次记录，请刷新后再修改。'
    }
  }
  function scheduleExpiry() {
    clearTimeout(expiry); expire()
    if (subscriptions.size && state.readState === 'fresh') expiry = setTimeout(expire, Math.max(0, freshUntil - Date.now()))
  }
  function schedule() {
    clearTimeout(timer)
    if (!subscriptions.size || !visible() || pending) return
    const delay = Math.min(120000, interval() * 2 ** Math.min(Math.max(0, failures - 1), 2))
    timer = setTimeout(() => void refresh(), Math.max(0, lastFinishedAt + delay - Date.now()))
  }
  function refresh(force = false, interactive = false): Promise<void> {
    if (interactive) state.refreshing = true
    if (pending) {
      // A cached GET cannot satisfy an explicit re-sample. Queue one forced read.
      if (force && !activeForce) queuedForce = true
      return pending
    }
    clearTimeout(timer); expire()
    const version = generation
    state.loading = !state.snapshot; state.updating = true
    pending = (async () => {
      let forced = force
      do {
        activeForce = forced; queuedForce = false
        const request = new AbortController(); controller = request
        const deadline = setTimeout(() => request.abort(), 25000)
        try {
          const snapshot = decodeSnapshot(await load(request.signal, forced))
          if (version !== generation) return
          state.snapshot = snapshot; state.readState = snapshot.readState; state.error = ''; failures = 0
          // Repeated old cached samples must not extend write eligibility forever.
          if (snapshot.sampledAt !== lastSampledAt) {
            freshUntil = Math.min(Date.now(), Date.parse(snapshot.sampledAt)) + 90000; lastSampledAt = snapshot.sampledAt
          }
          scheduleExpiry()
        } catch (error) {
          if (version !== generation) return
          failures++
          if (error instanceof StoragePermissionError) { state.snapshot = null; queuedForce = false; lastSampledAt = '' }
          state.readState = state.snapshot ? 'stale' : 'unavailable'
          state.error = request.signal.aborted ? '存储读取超时，保留上次记录，请稍后重试。' : error instanceof Error ? error.message : '存储读取失败'
        } finally { clearTimeout(deadline) }
        if (version !== generation) return
        forced = queuedForce
      } while (forced)
    })().finally(() => {
      if (version === generation) {
        pending = undefined; controller = undefined; state.loading = false; state.updating = false; state.refreshing = false
        lastFinishedAt = Date.now(); scheduleExpiry(); schedule()
      }
    })
    return pending
  }
  function resume() {
    scheduleExpiry()
    if (visible() && (!state.snapshot || state.readState !== 'fresh' || Date.now() - lastFinishedAt >= interval())) void refresh()
    else schedule()
  }
  function visibility() { clearTimeout(timer); if (visible()) resume() }
  function acquire(milliseconds = 30000) {
    const id = Symbol('storage-reader'); subscriptions.set(id, Math.max(1000, milliseconds))
    if (subscriptions.size === 1 && typeof document !== 'undefined') document.addEventListener('visibilitychange', visibility)
    resume()
    let released = false
    return () => {
      if (released) return
      released = true; subscriptions.delete(id)
      if (!subscriptions.size) {
        generation++; clearTimeout(timer); clearTimeout(expiry); controller?.abort(); controller = undefined; pending = undefined; queuedForce = false
        state.loading = false; state.updating = false; state.refreshing = false
        if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', visibility)
      } else schedule()
    }
  }
  return {state, refresh, acquire}
}
export const storageQuery = createStorageQuery()
