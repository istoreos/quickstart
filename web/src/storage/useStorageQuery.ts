import {onMounted, onBeforeUnmount} from 'vue'
import {storageQuery} from './query'
export function useStorageQuery(subscribe = true, milliseconds = 30000) {
  let release: (() => void) | undefined
  onMounted(() => { if (subscribe) release = storageQuery.acquire(milliseconds) })
  onBeforeUnmount(() => release?.())
  return storageQuery
}
