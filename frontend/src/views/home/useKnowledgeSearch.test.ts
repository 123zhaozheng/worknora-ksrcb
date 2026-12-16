import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test, { type TestContext } from 'node:test'
import * as vue from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'

type Space = 'personal' | 'department' | 'plaza'
type Scope = 'all' | Space
type Library = {
  kb_id: string
  name: string
  space: Space
  description?: string
  category?: string
  owner?: { name: string }
}
type DocumentRow = { id: string; knowledge_base_id: string; title?: unknown; file_name?: string }
type SearchPage = { success: boolean; data: DocumentRow[]; has_more?: boolean; total?: number }
type LibraryPage = { total: number; items: Library[] }
type LibraryParams = { space: Space; page?: number; page_size?: number; q?: string; [key: string]: unknown }

const library = (kb_id: string, name: string, space: Space = 'personal', description = ''): Library =>
  ({ kb_id, name, space, description })

async function settle() {
  for (let i = 0; i < 3; i++) await flush()
}

interface SetupOptions {
  catalogs?: Partial<Record<Space, Library[]>>
  libraries?: (params: LibraryParams, signal?: AbortSignal) => Promise<LibraryPage>
  search?: (
    query: string,
    offset: number,
    limit: number,
    fileTypes?: string[],
    options?: { signal?: AbortSignal },
  ) => Promise<SearchPage>
  overview?: { recent: Library[] } & Partial<Record<Space, { total: number }>>
}

function setup(t: TestContext, options: SetupOptions = {}) {
  const f = fixture(t)
  const catalogs: Record<Space, Library[]> = {
    personal: options.catalogs?.personal ?? [],
    department: options.catalogs?.department ?? [],
    plaza: options.catalogs?.plaza ?? [],
  }
  const identity = vue.ref('u1:t1:viewer')
  const libraries = t.mock.fn(async (params: LibraryParams, signal?: AbortSignal) => {
    if (options.libraries) return options.libraries(params, signal)
    const all = catalogs[params.space]
    const page = Math.max(1, params.page ?? 1)
    const size = Math.max(1, params.page_size ?? 100)
    const start = (page - 1) * size
    return { total: all.length, items: all.slice(start, start + size) }
  })
  const searchKnowledge = t.mock.fn(async (
    query: string,
    offset: number,
    limit: number,
    fileTypes?: string[],
    requestOptions?: { signal?: AbortSignal },
  ) => {
    if (options.search) return options.search(query, offset, limit, fileTypes, requestOptions)
    return { success: true, data: [], has_more: false }
  })
  const overview = t.mock.fn(async () => options.overview ?? { recent: catalogs.personal.slice(0, 4) })
  const { useKnowledgeSearch } = f.evaluate(readFileSync(new URL('./useKnowledgeSearch.ts', import.meta.url), 'utf8'), {
    vue,
    '@/api/bankSpace': { bankSpace: { libraries, overview } },
    '@/api/knowledge-base': { searchKnowledge },
  })
  let search!: ReturnType<typeof import('./useKnowledgeSearch')['useKnowledgeSearch']>
  f.mount({ setup() { search = useKnowledgeSearch(() => identity.value); return {} } })
  async function open() {
    search.visible.value = true
    await settle()
  }
  async function typeQuery(value: string, tick = true) {
    search.draft.value = value
    await vue.nextTick()
    if (tick) {
      t.mock.timers.tick(250)
      await settle()
    }
  }
  async function switchMode(mode: 'ask' | 'document' | 'library') {
    search.mode.value = mode
    await settle()
  }
  async function switchScope(scope: Scope) {
    search.scope.value = scope
    await settle()
  }
  return { search, identity, libraries, searchKnowledge, overview, open, typeQuery, switchMode, switchScope }
}

test('ask is default, blank shows recent navigation, and typing never queries documents', async t => {
  const recent = library('mine', '信贷制度')
  const { search, searchKnowledge, libraries, overview, open, typeQuery, switchScope } = setup(t, { catalogs: { personal: [recent] } })
  await open()
  assert.equal(search.mode.value, 'ask')
  assert.equal(search.libraries.value[0].title, '信贷制度')
  assert.equal(overview.mock.calls.length, 1)
  assert.equal(searchKnowledge.mock.calls.length, 0)

  await typeQuery('贷款怎么申请')
  assert.equal(search.libraries.value.length, 0)
  assert.equal(search.searching.value, false)
  assert.equal(searchKnowledge.mock.calls.length, 0)
  assert.equal(libraries.mock.calls.length, 0)

  await switchScope('department')
  assert.equal(searchKnowledge.mock.calls.length, 0)
  assert.equal(search.files.value.length, 0)
})

test('only confirmed zero totals across all spaces collapse the search controls', async t => {
  const overview = { recent: [], personal: { total: 1 }, department: { total: 0 }, plaza: { total: 0 } }
  const { search, open, switchScope } = setup(t, { overview })
  await open()
  assert.equal(search.emptyCatalog.value, false)
  await switchScope('plaza')
  assert.equal(search.emptyCatalog.value, false)
  overview.personal.total = 0
  await switchScope('all')
  assert.equal(search.emptyCatalog.value, true)
  await switchScope('personal')
  assert.equal(search.emptyCatalog.value, false)
})

test('document mode filters only trimmed real title in scope, dedupes, and walks raw pages', async t => {
  const personal = library('p', '个人库', 'personal')
  const department = library('d', '部门库', 'department')
  const filenameOnly = Array.from({ length: 50 }, (_, index) => ({
    id: `file-${index}`,
    knowledge_base_id: 'p',
    title: index % 2 ? '' : '无关文档',
    file_name: 'target-plan.pdf',
  }))
  const matches = [
    { id: 'doc-p', knowledge_base_id: 'p', title: '  Annual TARGET plan  ' },
    { id: 'doc-p', knowledge_base_id: 'p', title: 'Annual TARGET plan' },
    { id: 'doc-d', knowledge_base_id: 'd', title: 'TARGET 部门手册' },
    { id: 'doc-outside', knowledge_base_id: 'outside', title: 'TARGET 外部库' },
    { id: 'empty-title', knowledge_base_id: 'p', title: '   ', file_name: 'TARGET.pdf' },
  ]
  const { search, searchKnowledge, open, switchScope } = setup(t, {
    catalogs: { personal: [personal], department: [department] },
    search: async (query, offset) => {
      if (query !== 'target') return { success: true, data: [], has_more: false }
      if (offset === 0) return { success: true, data: filenameOnly, has_more: true, total: 999 }
      if (offset === 50) return { success: true, data: matches, has_more: false, total: 999 }
      return { success: true, data: [], has_more: false }
    },
  })
  search.mode.value = 'document'
  search.draft.value = 'target'
  await open()
  assert.deepEqual(Array.from(search.files.value, hit => hit.title), ['Annual TARGET plan', 'TARGET 部门手册'])
  assert.deepEqual(Array.from(search.files.value, hit => hit.kb.kb_id), ['p', 'd'])
  assert.deepEqual(searchKnowledge.mock.calls.map(call => call.arguments[1]), [0, 50])
  assert.equal(searchKnowledge.mock.calls[0].arguments[2], 100)

  await switchScope('department')
  assert.deepEqual(Array.from(search.files.value, hit => hit.title), ['TARGET 部门手册'])
  assert.deepEqual(Array.from(search.files.value, hit => hit.kb.kb_id), ['d'])
  assert.deepEqual(searchKnowledge.mock.calls.map(call => call.arguments[1]), [0, 50, 0, 50])
})

test('next result page consumes buffered title matches before reading more upstream pages', async t => {
  const personal = library('p', '个人库', 'personal')
  const first = Array.from({ length: 15 }, (_, index) => ({
    id: `p-${index}`, knowledge_base_id: 'p', title: `制度 ${index}`,
  }))
  const second = Array.from({ length: 12 }, (_, index) => ({
    id: `n-${index}`, knowledge_base_id: 'p', title: `制度 续 ${index}`,
  }))
  const { search, searchKnowledge, open } = setup(t, {
    catalogs: { personal: [personal] },
    search: async (_query, offset) => {
      if (offset === 0) return { success: true, data: first, has_more: true }
      if (offset === 15) return { success: true, data: second, has_more: false }
      throw new Error(`unexpected offset ${offset}`)
    },
  })
  search.mode.value = 'document'
  search.draft.value = '制度'
  await open()
  assert.equal(search.files.value.length, 10)
  assert.equal(search.hasMore.value, true)
  assert.deepEqual(searchKnowledge.mock.calls.map(call => call.arguments[1]), [0])

  await search.loadMore()
  await settle()
  assert.equal(search.files.value.length, 20)
  assert.equal(search.hasMore.value, true)
  assert.deepEqual(searchKnowledge.mock.calls.map(call => call.arguments[1]), [0, 15])

  await search.loadMore()
  await settle()
  assert.equal(search.files.value.length, 27)
  assert.equal(search.hasMore.value, false)
  assert.deepEqual(searchKnowledge.mock.calls.map(call => call.arguments[1]), [0, 15])
})

test('library mode pages authorized catalogs and filters only names, keeping same names and deduping entries', async t => {
  const descriptionOnly: Library = {
    ...library('p-0', '普通库0', 'personal', '目标库名'),
    category: '目标库名',
    owner: { name: '目标库名' },
  }
  const firstPage = [descriptionOnly, ...Array.from({ length: 99 }, (_, index) => library(`p-${index + 1}`, `普通库${index + 1}`))]
  const targetPersonal = library('target-p', '  目标库名  ', 'personal')
  const targetDepartment = library('target-d', '目标库名', 'department')
  const targetPlaza = library('target-p', '目标库名', 'plaza')
  const { search, libraries, open, switchScope } = setup(t, {
    catalogs: { personal: [...firstPage, targetPersonal], department: [targetDepartment], plaza: [targetPlaza] },
  })
  search.mode.value = 'library'
  search.draft.value = '目标库名'
  await open()
  assert.deepEqual(Array.from(search.libraries.value, hit => hit.kb.kb_id), ['target-p', 'target-d'])
  assert.deepEqual(Array.from(search.libraries.value, hit => hit.title), ['目标库名', '目标库名'])
  assert.deepEqual(Array.from(search.libraries.value, hit => hit.kb.space), ['personal', 'department'])
  assert.ok(libraries.mock.calls.some(call => call.arguments[0].space === 'personal' && call.arguments[0].page === 2))
  assert.ok(libraries.mock.calls.every(call => call.arguments[0].q === undefined))

  const callsBeforeScopeSwitch = libraries.mock.calls.length
  await switchScope('personal')
  assert.deepEqual(Array.from(search.libraries.value, hit => hit.kb.kb_id), ['target-p'])
  assert.equal(libraries.mock.calls.length, callsBeforeScopeSwitch)
})

test('input is debounced and switching mode or closing invalidates in-flight document requests', async t => {
  const personal = library('p', '个人库', 'personal')
  const records: Array<{
    query: string
    offset: number
    signal?: AbortSignal
    resolve: (page: SearchPage) => void
  }> = []
  const { search, searchKnowledge, open, typeQuery, switchMode } = setup(t, {
    catalogs: { personal: [personal] },
    search: (query, offset, _limit, _types, options) => new Promise<SearchPage>(resolve => {
      records.push({ query, offset, signal: options?.signal, resolve })
    }),
  })
  await open()
  await switchMode('document')
  await typeQuery('旧', false)
  assert.equal(search.searching.value, true)
  assert.equal(searchKnowledge.mock.calls.length, 0)
  t.mock.timers.tick(250)
  await settle()
  assert.equal(searchKnowledge.mock.calls.length, 1)
  const oldRequest = records[0]!
  assert.equal(oldRequest.query, '旧')
  assert.equal(oldRequest.signal?.aborted, false)

  await typeQuery('新', false)
  assert.equal(oldRequest.signal?.aborted, true)
  assert.equal(searchKnowledge.mock.calls.length, 1)
  t.mock.timers.tick(250)
  await settle()
  assert.equal(searchKnowledge.mock.calls.length, 2)
  const newerRequest = records[1]!
  newerRequest.resolve({ success: true, data: [{ id: 'new', knowledge_base_id: 'p', title: '新标题' }], has_more: false })
  await settle()
  assert.equal(search.files.value[0].title, '新标题')
  oldRequest.resolve({ success: true, data: [{ id: 'old', knowledge_base_id: 'p', title: '旧标题' }], has_more: false })
  await settle()
  assert.equal(search.files.value[0].title, '新标题')

  await typeQuery('在途', false)
  t.mock.timers.tick(250)
  await settle()
  const switchedRequest = records[2]!
  assert.equal(switchedRequest.signal?.aborted, false)
  await switchMode('library')
  assert.equal(switchedRequest.signal?.aborted, true)
  assert.equal(search.files.value.length, 0)
  assert.equal(search.libraries.value.length, 0)
  assert.equal(searchKnowledge.mock.calls.length, 3)

  await switchMode('document')
  const closingRequest = records[3]!
  search.visible.value = false
  await settle()
  assert.equal(closingRequest.signal?.aborted, true)
  closingRequest.resolve({ success: true, data: [{ id: 'late', knowledge_base_id: 'p', title: '新' }], has_more: false })
  await settle()
  assert.equal(search.files.value.length, 0)
  assert.equal(search.searching.value, false)
})

test('identity changes clear the authorization cache and invalidate late responses', async t => {
  const personal = library('p', '个人库', 'personal')
  const records: Array<{ signal?: AbortSignal; resolve: (page: SearchPage) => void }> = []
  const { search, identity, libraries, open, typeQuery, switchMode } = setup(t, {
    catalogs: { personal: [personal] },
    search: (_query, _offset, _limit, _types, options) => new Promise<SearchPage>(resolve => {
      records.push({ signal: options?.signal, resolve })
    }),
  })
  await open()
  await switchMode('library')
  await typeQuery('个人')
  assert.equal(search.libraries.value.length, 1)
  const callsBeforeIdentityChange = libraries.mock.calls.length
  assert.equal(callsBeforeIdentityChange, 3)

  identity.value = 'u2:t2:viewer'
  await settle()
  assert.equal(search.libraries.value.length, 0)
  await search.run()
  await settle()
  assert.equal(libraries.mock.calls.length, callsBeforeIdentityChange + 3)

  await switchMode('document')
  const inFlight = records[0]!
  identity.value = 'u3:t3:viewer'
  assert.equal(inFlight.signal?.aborted, true)
  inFlight.resolve({ success: true, data: [{ id: 'late', knowledge_base_id: 'p', title: '个人' }], has_more: false })
  await settle()
  assert.equal(search.files.value.length, 0)
})

test('document failure stays in document mode and retry runs a clean query', async t => {
  let offline = true
  const { search, open } = setup(t, {
    catalogs: { personal: [library('p', '个人库')] },
    search: async () => {
      if (offline) throw new Error('offline')
      return { success: true, data: [{ id: 'd', knowledge_base_id: 'p', title: '目标手册' }], has_more: false }
    },
  })
  search.mode.value = 'document'
  search.draft.value = '目标'
  await open()
  assert.equal(search.docsUnavailable.value, true)
  assert.equal(search.files.value.length, 0)
  assert.equal(search.mode.value, 'document')

  offline = false
  await search.run()
  await settle()
  assert.equal(search.docsUnavailable.value, false)
  assert.equal(search.files.value[0].title, '目标手册')
})
