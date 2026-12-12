import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { bankSpace, type LibrarySummary, type Space } from '@/api/bankSpace'
import { searchKnowledge } from '@/api/knowledge-base'

const spaces: Space[] = ['personal', 'department', 'plaza']
export type Scope = 'all' | Space
export const scopes: Scope[] = ['all', ...spaces]

export interface Hit { kb: LibrarySummary; title: string; documentId?: string }

// Only retain the accessible library index while the dialog is open. Typing a new
// query cancels its predecessor, but not the shared in-flight index for this session.
async function loadIndex(space: Space, signal: AbortSignal) {
  const items = new Map<string, LibrarySummary>()
  for (let page = 1; !signal.aborted; page++) {
    const result = await bankSpace.libraries({ space, page, page_size: 100 }, signal)
    const previous = items.size
    for (const item of result.items) items.set(item.kb_id, item)
    if (items.size >= result.total || previous === items.size) break
  }
  return items
}

async function documents(q: string, indexes: Promise<Map<string, LibrarySummary>>[], signal: AbortSignal) {
  const fetchPage = (offset: number) => searchKnowledge(q, offset, 50, undefined, { signal })
  const [first, maps] = await Promise.all([fetchPage(0), Promise.all(indexes)])
  const known = new Map<string, LibrarySummary>()
  for (const m of maps) for (const [id, kb] of m) if (!known.has(id)) known.set(id, kb)
  const hits: Hit[] = []
  let reply = first, offset = 0
  while (!signal.aborted && known.size) {
    if (!reply?.success || !Array.isArray(reply.data)) throw new Error('Invalid document search result')
    for (const d of reply.data) {
      const kb = known.get(String(d.knowledge_base_id || ''))
      if (kb && d.id) hits.push({ kb, title: String(d.title || d.file_name || ''), documentId: String(d.id) })
      if (hits.length >= 10) return hits
    }
    if (!reply.has_more || !reply.data.length) break
    offset += reply.data.length
    reply = await fetchPage(offset)
  }
  return hits
}

export function useKnowledgeSearch() {
  const draft = ref(''), scope = ref<Scope>('all'), visible = ref(false)
  const keyword = computed(() => draft.value.trim())
  const libraries = shallowRef<Hit[]>([]), files = shallowRef<Hit[]>([])
  const scopeLibraries = shallowRef<LibrarySummary[]>([])
  const searching = ref(false), failed = ref(false), docsUnavailable = ref(false)
  const index = new Map<Space, ReturnType<typeof loadIndex>>()
  let session: AbortController | undefined
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function spaceIndex(space: Space) {
    let found = index.get(space)
    if (!found) {
      session ??= new AbortController()
      found = loadIndex(space, session.signal)
      found.catch(() => { if (index.get(space) === found) index.delete(space) })
      index.set(space, found)
    }
    return found
  }

  async function run() {
    clearTimeout(timer)
    request?.abort()
    if (!visible.value) return
    const { signal } = request = new AbortController()
    const q = keyword.value, sc = scope.value
    const targets = sc === 'all' ? spaces : [sc]
    searching.value = true
    failed.value = docsUnavailable.value = false
    const findLibraries = async () => {
      if (!q && sc === 'all') return (await bankSpace.overview(signal)).recent.slice(0, 4)
      const results = await Promise.all(targets.map(space => bankSpace.libraries({
        space, q: q || undefined, page_size: !q ? 4 : sc === 'all' ? 5 : 10, sort: 'updated',
      }, signal)))
      const seen = new Set<string>()
      return results.flatMap(r => r.items).filter(i => !seen.has(i.kb_id) && !!seen.add(i.kb_id))
    }
    const indexes = q ? targets.map(spaceIndex) : []
    const [lib, doc, catalog] = await Promise.allSettled([
      findLibraries(),
      q ? documents(q, indexes, signal) : Promise.resolve([]),
      Promise.all(indexes),
    ])
    if (signal.aborted) return
    if (lib.status === 'fulfilled') libraries.value = lib.value.map(kb => ({ kb, title: kb.name }))
    else failed.value = true
    if (doc.status === 'fulfilled') files.value = doc.value
    else docsUnavailable.value = true
    if (catalog.status === 'fulfilled') {
      scopeLibraries.value = catalog.value.flatMap((items, index) =>
        [...items.values()].map(item => ({ ...item, space: targets[index] })))
    }
    searching.value = false
  }

  function reset() {
    clearTimeout(timer)
    request?.abort()
    libraries.value = []
    files.value = []
    scopeLibraries.value = []
    failed.value = docsUnavailable.value = searching.value = false
  }
  function dispose() {
    reset()
    session?.abort()
    session = undefined
    index.clear()
  }
  watch([visible, keyword, scope], ([open, q, sc], [wasOpen, , oldScope]) => {
    if (!open) { dispose(); return }
    reset()
    if (q && wasOpen && oldScope === sc) {
      searching.value = true
      timer = setTimeout(run, 240)
    } else void run()
  })
  onBeforeUnmount(dispose)
  return { visible, draft, keyword, scope, searching, failed, docsUnavailable, libraries, files, scopeLibraries, run }
}
