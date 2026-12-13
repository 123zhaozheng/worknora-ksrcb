import { computed, inject, onScopeDispose, provide, ref, shallowRef, watch, type InjectionKey } from 'vue'
import { bankSpace, type DocumentNotice, type MyAccess } from '@/api/bankSpace'

type FileRef = { id: string; parse_status?: string; updated_at?: string }
type Snapshot = FileRef & { readerStatus?: string }
type Entry = Snapshot & { status: 'pending' | 'loaded' | 'failed' }
const context: InjectionKey<ReturnType<typeof provideNotices>> = Symbol('document-notices')

export function provideNotices(kb: () => string, access: () => MyAccess | null | undefined, files: () => FileRef[]) {
  const items = shallowRef<Record<string, DocumentNotice>>({})
  const failed = ref(false)
  const generation = ref(0)
  let entries = new Map<string, Entry>()
  let active: { controller: AbortController; batch: Entry[] } | undefined
  let disposed = false

  function reset() {
    active?.controller.abort()
    active = undefined
    entries.clear()
    items.value = {}
    failed.value = false
    generation.value++
  }
  watch([kb, access], reset, { deep: true, flush: 'sync' })
  onScopeDispose(() => {
    disposed = true
    active?.controller.abort()
  })

  const listed = computed(() => {
    const unique = new Map<string, Snapshot>()
    if (!kb() || !access()?.notices) return unique
    for (const file of files()) {
      if (!file.id) continue
      const previous = unique.get(file.id)
      unique.set(file.id, {
        id: file.id,
        parse_status: file.parse_status ?? previous?.parse_status,
        updated_at: file.updated_at ?? previous?.updated_at,
        readerStatus: file.parse_status && file.parse_status !== previous?.parse_status ? previous?.parse_status : undefined,
      })
    }
    return unique
  })

  const isCurrent = (entry: Entry) => entries.get(entry.id) === entry
  async function loadNext() {
    if (active) return
    const batch: Entry[] = []
    for (const entry of entries.values()) {
      if (entry.status === 'pending') batch.push(entry)
      if (batch.length === 100) break
    }
    if (!batch.length) return
    const controller = new AbortController()
    active = { controller, batch }
    try {
      const rows = await bankSpace.notices(kb(), batch.map(entry => entry.id), controller.signal)
      if (controller.signal.aborted) return
      const next = { ...items.value }
      for (const entry of batch) {
        if (!isCurrent(entry)) continue
        entry.status = 'loaded'
        if (rows[entry.id]) next[entry.id] = rows[entry.id]
      }
      items.value = next
    } catch {
      if (controller.signal.aborted) return
      for (const entry of batch) {
        if (!isCurrent(entry)) continue
        entry.status = 'failed'
        failed.value = true
      }
    }
    if (controller.signal.aborted) return
    active = undefined
    void loadNext()
  }

  function reconcile(refreshId?: string) {
    const next = new Map<string, Entry>()
    const retained: Record<string, DocumentNotice> = {}
    for (const file of listed.value.values()) {
      const cached = entries.get(file.id)
      if (cached && file.id !== refreshId && cached.updated_at === file.updated_at &&
          cached.parse_status === file.parse_status && cached.readerStatus === file.readerStatus) {
        next.set(file.id, cached)
        if (items.value[file.id]) retained[file.id] = items.value[file.id]
      } else {
        next.set(file.id, { ...file, status: 'pending' })
      }
    }
    entries = next
    items.value = retained
    failed.value = Array.from(entries.values()).some(entry => entry.status === 'failed')
    if (active && !active.batch.some(isCurrent)) {
      active.controller.abort()
      active = undefined
    }
    void loadNext()
  }
  watch([generation, listed], () => reconcile(), { immediate: true })

  function refresh(target?: string | Event) {
    if (disposed) return
    if (typeof target !== 'string') reset()
    else if (listed.value.has(target)) reconcile(target)
  }
  const state = { items, kb, access, refresh, failed }
  provide(context, state)
  return state
}

export function useNotices(id: () => string) {
  const state = inject(context, undefined)
  return { state, notice: computed(() => state?.items.value[id()]) }
}
