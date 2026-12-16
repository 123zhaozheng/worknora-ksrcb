import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { bankSpace, type LibrarySummary, type Space } from '@/api/bankSpace'
import { searchKnowledge } from '@/api/knowledge-base'

const spaces: Space[] = ['personal', 'department', 'plaza']
export type Scope = 'all' | Space
export const scopes: Scope[] = ['all', ...spaces]
export type SearchMode = 'ask' | 'document' | 'library'
export const searchModes: SearchMode[] = ['ask', 'document', 'library']

export interface Hit { kb: LibrarySummary; title: string; documentId?: string }

const RESULT_PAGE_SIZE = 10
const SOURCE_PAGE_SIZE = 100
const DEBOUNCE_MS = 240

type DocumentRow = { id?: unknown; knowledge_base_id?: unknown; title?: unknown }
type SearchReply = { success?: boolean; data?: DocumentRow[]; has_more?: boolean; total?: number }
interface DocumentCursor {
  query: string
  scope: Scope
  targets: Space[]
  catalogs: Map<Space, Map<string, LibrarySummary>>
  buffer: Hit[]
  seen: Set<string>
  offset: number
  upstreamMore: boolean
}

const cleanText = (value: unknown) => typeof value === 'string' ? value.trim() : ''
const identifier = (value: unknown) => typeof value === 'string'
  ? value.trim()
  : typeof value === 'number' ? String(value) : ''
const matchesLiteral = (value: unknown, query: string) => {
  const text = cleanText(value)
  return !!text && text.toLowerCase().includes(query.toLowerCase())
}

// Load the complete authorized catalog for one space. Find-library filtering
// happens only after the catalog is assembled, and the cache is tied to the
// dialog session and current identity.
async function loadIndex(space: Space, signal: AbortSignal) {
  const items = new Map<string, LibrarySummary>()
  for (let page = 1; !signal.aborted; page++) {
    const result = await bankSpace.libraries({ space, page, page_size: 100, sort: 'updated' }, signal)
    if (signal.aborted) break
    const batch = Array.isArray(result?.items) ? result.items : []
    const previous = items.size
    for (const item of batch) {
      if (!item?.kb_id) continue
      items.set(item.kb_id, { ...item, space })
    }
    const total = Number(result?.total)
    if (!batch.length || batch.length < 100
      || (Number.isFinite(total) && items.size >= total)
      || items.size === previous) break
  }
  return items
}

async function fetchDocuments(query: string, offset: number, signal: AbortSignal) {
  const reply = await searchKnowledge(query, offset, SOURCE_PAGE_SIZE, undefined, { signal }) as SearchReply | undefined
  if (!reply?.success || !Array.isArray(reply.data)) throw new Error('Invalid document search result')
  return reply
}

function findScopedLibrary(cursor: DocumentCursor, kbId: string) {
  for (const space of cursor.targets) {
    const kb = cursor.catalogs.get(space)?.get(kbId)
    if (kb) return kb
  }
  return undefined
}

function appendDocumentPage(cursor: DocumentCursor, reply: SearchReply) {
  const rows = reply.data ?? []
  for (const row of rows) {
    const documentId = identifier(row?.id)
    const kbId = identifier(row?.knowledge_base_id)
    if (!documentId || !kbId || cursor.seen.has(documentId)) continue
    const kb = findScopedLibrary(cursor, kbId)
    if (!kb) continue
    const title = cleanText(row?.title)
    if (!title || !matchesLiteral(title, cursor.query)) continue
    cursor.seen.add(documentId)
    cursor.buffer.push({ kb, title, documentId })
  }
  cursor.offset += rows.length
  cursor.upstreamMore = reply.has_more === true && rows.length > 0
}

async function consumeDocuments(cursor: DocumentCursor, count: number, signal: AbortSignal) {
  while (!signal.aborted && cursor.buffer.length < count && cursor.upstreamMore) {
    const reply = await fetchDocuments(cursor.query, cursor.offset, signal)
    appendDocumentPage(cursor, reply)
  }
  return cursor.buffer.splice(0, count)
}

export function useKnowledgeSearch(invalidationKey?: () => unknown) {
  const draft = ref(''), mode = ref<SearchMode>('ask'), scope = ref<Scope>('all'), visible = ref(false)
  const keyword = computed(() => draft.value.trim())
  const libraries = shallowRef<Hit[]>([]), files = shallowRef<Hit[]>([])
  const scopeLibraries = shallowRef<LibrarySummary[]>([])
  const emptyCatalog = ref(false)
  const searching = ref(false), loadingMore = ref(false), hasMore = ref(false)
  const failed = ref(false), docsUnavailable = ref(false)
  const index = new Map<Space, Promise<Map<string, LibrarySummary>>>()
  let session: AbortController | undefined
  let request: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  let sequence = 0
  let documentCursor: DocumentCursor | undefined
  let libraryMatches: Hit[] = []
  let libraryShown = 0

  function spaceIndex(space: Space) {
    let found = index.get(space)
    if (!found) {
      session ??= new AbortController()
      found = loadIndex(space, session.signal)
      index.set(space, found)
      void found.catch(() => { if (index.get(space) === found) index.delete(space) })
    }
    return found
  }

  function catalogFor(targets: Space[], maps: Map<string, LibrarySummary>[]) {
    return targets.flatMap((space, position) =>
      [...maps[position].values()].map(kb => ({ ...kb, space })))
  }

  function isCurrent(runId: number, signal: AbortSignal) {
    return runId === sequence && !signal.aborted && visible.value
  }

  function resetResults() {
    clearTimeout(timer)
    timer = undefined
    request?.abort()
    request = undefined
    sequence++
    libraries.value = []
    files.value = []
    scopeLibraries.value = []
    emptyCatalog.value = false
    documentCursor = undefined
    libraryMatches = []
    libraryShown = 0
    hasMore.value = searching.value = loadingMore.value = false
    failed.value = docsUnavailable.value = false
  }

  async function loadNavigation(selectedScope: Scope, signal: AbortSignal) {
    const items: LibrarySummary[] = []
    let allSpacesEmpty = false
    if (selectedScope === 'all') {
      const result = await bankSpace.overview(signal)
      if (Array.isArray(result?.recent)) items.push(...result.recent)
      allSpacesEmpty = spaces.every(space => result?.[space]?.total === 0)
    } else {
      const result = await bankSpace.libraries({
        space: selectedScope, page_size: 4, sort: 'updated',
      }, signal)
      if (Array.isArray(result?.items)) items.push(...result.items)
    }
    const seen = new Set<string>()
    const recent: LibrarySummary[] = []
    for (const item of items) {
      if (!item?.kb_id || seen.has(item.kb_id)) continue
      seen.add(item.kb_id)
      recent.push(item)
      if (recent.length === 4) break
    }
    return { recent, allSpacesEmpty }
  }

  async function searchLibraries(query: string, selectedScope: Scope) {
    const targets = selectedScope === 'all' ? spaces : [selectedScope]
    const maps = await Promise.all(targets.map(spaceIndex))
    const catalog = catalogFor(targets, maps)
    const seen = new Set<string>()
    const matches: Hit[] = []
    for (const kb of catalog) {
      if (!kb.kb_id || seen.has(kb.kb_id)) continue
      seen.add(kb.kb_id)
      if (!matchesLiteral(kb.name, query)) continue
      matches.push({ kb, title: cleanText(kb.name) })
    }
    return { catalog, matches }
  }

  async function searchDocuments(query: string, selectedScope: Scope, signal: AbortSignal) {
    const targets = selectedScope === 'all' ? spaces : [selectedScope]
    const mapsPromise = Promise.all(targets.map(spaceIndex))
    const firstPromise = fetchDocuments(query, 0, signal)
    const [maps, firstPage] = await Promise.all([mapsPromise, firstPromise])
    const catalogs = new Map<Space, Map<string, LibrarySummary>>()
    targets.forEach((space, position) => catalogs.set(space, maps[position]))
    const cursor: DocumentCursor = {
      query, scope: selectedScope, targets, catalogs,
      buffer: [], seen: new Set(), offset: 0, upstreamMore: true,
    }
    appendDocumentPage(cursor, firstPage)
    const hits = await consumeDocuments(cursor, RESULT_PAGE_SIZE, signal)
    return { cursor, hits, catalog: catalogFor(targets, maps) }
  }

  async function run() {
    resetResults()
    if (!visible.value) return
    const q = keyword.value, sc = scope.value, currentMode = mode.value
    if ((currentMode === 'ask' && q) || (currentMode !== 'ask' && !q)) return
    const controller = new AbortController()
    request = controller
    const runId = sequence
    const { signal } = controller
    searching.value = true
    try {
      if (currentMode === 'ask') {
        const nav = await loadNavigation(sc, signal)
        if (!isCurrent(runId, signal)) return
        emptyCatalog.value = nav.allSpacesEmpty && !nav.recent.length
        libraries.value = nav.recent.map(kb => ({ kb, title: kb.name }))
      } else if (currentMode === 'library') {
        const result = await searchLibraries(q, sc)
        if (!isCurrent(runId, signal)) return
        scopeLibraries.value = result.catalog
        libraryMatches = result.matches
        libraryShown = Math.min(RESULT_PAGE_SIZE, libraryMatches.length)
        libraries.value = libraryMatches.slice(0, libraryShown)
        hasMore.value = libraryShown < libraryMatches.length
      } else {
        const result = await searchDocuments(q, sc, signal)
        if (!isCurrent(runId, signal)) return
        scopeLibraries.value = result.catalog
        documentCursor = result.cursor
        files.value = result.hits
        hasMore.value = result.cursor.buffer.length > 0 || result.cursor.upstreamMore
      }
    } catch {
      if (!isCurrent(runId, signal)) return
      if (currentMode === 'document') docsUnavailable.value = true
      else failed.value = true
    } finally {
      if (request === controller) request = undefined
      if (isCurrent(runId, signal)) searching.value = false
    }
  }

  async function loadMore() {
    if (!visible.value || searching.value || loadingMore.value || !hasMore.value) return
    if (mode.value === 'library') {
      libraryShown = Math.min(libraryShown + RESULT_PAGE_SIZE, libraryMatches.length)
      libraries.value = libraryMatches.slice(0, libraryShown)
      hasMore.value = libraryShown < libraryMatches.length
      return
    }
    const cursor = documentCursor
    if (mode.value !== 'document' || !cursor || cursor.query !== keyword.value || cursor.scope !== scope.value) return
    request?.abort()
    const controller = new AbortController()
    request = controller
    const runId = ++sequence
    const { signal } = controller
    loadingMore.value = true
    failed.value = docsUnavailable.value = false
    try {
      const more = await consumeDocuments(cursor, RESULT_PAGE_SIZE, signal)
      if (!isCurrent(runId, signal)) return
      const seen = new Set(files.value.map(hit => hit.documentId))
      files.value = [...files.value, ...more.filter(hit => !seen.has(hit.documentId))]
      hasMore.value = cursor.buffer.length > 0 || cursor.upstreamMore
    } catch {
      if (!isCurrent(runId, signal)) return
      docsUnavailable.value = true
    } finally {
      if (request === controller) request = undefined
      if (isCurrent(runId, signal)) loadingMore.value = false
    }
  }

  function dispose() {
    resetResults()
    session?.abort()
    session = undefined
    index.clear()
  }

  watch([visible, mode, scope, keyword], ([open, currentMode, currentScope, q], [wasOpen, oldMode, oldScope, oldQuery]) => {
    if (!open) { dispose(); return }
    resetResults()
    if (currentMode === 'ask') {
      if (!q) void run()
      return
    }
    if (!q) return
    if (wasOpen && oldMode === currentMode && oldScope === currentScope && oldQuery !== q) {
      searching.value = true
      timer = setTimeout(() => { timer = undefined; void run() }, DEBOUNCE_MS)
    } else {
      void run()
    }
  })
  if (invalidationKey) watch(invalidationKey, () => dispose(), { flush: 'sync' })
  onBeforeUnmount(dispose)
  return {
    visible, draft, keyword, mode, scope, searching, loadingMore, failed, docsUnavailable, hasMore,
    libraries, files, scopeLibraries, emptyCatalog, run, loadMore, invalidate: dispose,
  }
}
