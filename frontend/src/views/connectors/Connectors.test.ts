import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
import * as capabilities from './capabilities.ts'

const plain = (value: unknown) => JSON.parse(JSON.stringify(value))

const libraries=[
  {kb_id:'mine',title:'我的制度草稿',kind:'personal'},
  {kb_id:'governed',title:'获准转授的制度',kind:'published'},
]

test('new connections require explicit library selection and map capabilities per kind',async t=>{
  const auth=reactive({currentUserId:'employee',effectiveTenantId:42,hasRole:(role:string)=>role==='viewer'})
  const requests:{app:string;kbs:string[];tools:string[]}[]=[]
  const f=fixture(t).component(new URL('./Connectors.vue',import.meta.url),{
    '@/stores/auth':{useAuthStore:()=>auth},
    './capabilities':capabilities,
    '@/api/personalConnector':{
      listConnections:async()=>[],listConnectorLibraries:async()=>libraries,
      createConnection:async(app:string,kbs:string[],tools:string[])=>{requests.push({app,kbs:[...kbs],tools:[...tools]});throw new Error('mock')},
      revokeConnection:async()=>{},
    },
  })
  await flush()
  f.vm.open()
  assert.deepEqual(Array.from(f.vm.picked),[])
  assert.equal(f.vm.allPicked,false)
  assert.deepEqual(Array.from(f.vm.caps),['browse','search','read'])
  assert.equal(f.vm.canSave,false)
  f.vm.app='内网办公'
  await f.vm.issue()
  assert.equal(requests.length,0)
  f.vm.togglePickAll()
  assert.deepEqual(Array.from(f.vm.picked),['mine','governed'])
  assert.equal(f.vm.allPicked,true)
  assert.equal(f.vm.canSave,true)
  assert.deepEqual(Array.from(f.vm.tools),['list_documents','list_published_documents','grep_chunks','search_published','read_document','read_published_excerpt'])

  // Only a department library: draft capabilities are not offered and no personal tools are sent.
  f.vm.caps=['search','draft']
  f.vm.picked=['governed']
  assert.deepEqual(Array.from(f.vm.caps),['search'])
  assert.deepEqual(Array.from(f.vm.offeredCaps,(c:any)=>c.key),['browse','search','read'])
  f.vm.caps=['search','draft']
  assert.deepEqual(Array.from(f.vm.tools),['search_published'])
  await f.vm.issue()
  assert.deepEqual(requests,[{app:'内网办公',kbs:['governed'],tools:['search_published']}])

  // Write-only is refused: a connection must be able to read something.
  f.vm.picked=['mine'];f.vm.caps=['draft']
  assert.equal(f.vm.canSave,false)
  f.vm.togglePickAll();assert.equal(f.vm.allPicked,true)
  f.vm.togglePickAll();assert.deepEqual(Array.from(f.vm.picked),[])
  f.vm.libraries = [{ ...libraries[0], read_only: true }]
  f.vm.picked = ['mine']
  f.vm.caps = ['read','draft','discard']
  assert.deepEqual(Array.from(f.vm.offeredCaps,(cap:any)=>cap.key),['browse','search','read'])
  assert.deepEqual(Array.from(f.vm.tools),['read_document'])
  f.vm.open()
  assert.deepEqual(Array.from(f.vm.picked),[])
  assert.deepEqual(Array.from(f.vm.caps),['browse','search','read'])
  assert.equal(f.vm.app,'')
})

test('connector selection follows the server limit and keeps existing connections accessible after a catalog failure', async t => {
  const auth = reactive({ currentUserId: 'viewer', effectiveTenantId: 1, hasRole: () => true })
  const catalog = Array.from({ length: 50 }, (_, i) => ({ ...libraries[0], kb_id: `kb-${i}` }))
  let offline = false
  const f = fixture(t).component(new URL('./Connectors.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth }, './capabilities': capabilities,
    '@/api/personalConnector': {
      listConnections: async () => [{ id: 'existing' }],
      listConnectorLibraries: async () => { if (offline) throw new Error('offline'); return [...catalog] },
    },
  })
  await flush()
  const vm = f.vm.$.setupState
  for (const count of [0, 1, 10, 50]) {
    vm.libraries = catalog.slice(0, count)
    vm.open()
    vm.app = '本地测试'
    assert.equal(vm.picked.length, 0)
    assert.equal(vm.canSave, false)
    vm.togglePickAll()
    assert.equal(vm.picked.length, count)
    assert.equal(vm.canSave, count > 0)
  }
  catalog.push({ ...libraries[0], kb_id: 'kb-50' })
  await vm.refresh()
  vm.open()
  vm.app = '本地测试'
  assert.equal(vm.picked.length, 0)
  vm.picked = catalog.map(item => item.kb_id)
  assert.equal(vm.canSave, false)
  vm.picked = vm.picked.slice(0, 50)
  assert.equal(vm.canSave, true)
  offline = true
  auth.effectiveTenantId++
  await flush()
  assert.equal(vm.dialog, 'none')
  assert.equal(vm.libraryError, true)
  assert.equal(vm.connections[0].id, 'existing')
  assert.equal(vm.libraries.length, 0)
})

test('connector receipt masks both copies together and clears the receipt when changing users', async t => {
  const auth = reactive({ currentUserId: 'viewer', effectiveTenantId: 1, hasRole: () => true })
  const { vm } = fixture(t).component(new URL('./Connectors.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth }, './capabilities': capabilities,
    '@/api/personalConnector': { listConnections: async () => [], listConnectorLibraries: async () => libraries },
  })
  await flush()
  const state = vm.$.setupState
  state.issued = { url: '/demo', token: 'test-value', name: '本地测试' }
  for (const visible of [false, true, false]) {
    state.showToken = visible
    assert.equal(state.configuration(state.displayToken).includes('test-value'), visible)
  }
  auth.currentUserId = 'next'
  assert.equal(state.issued, null)
  assert.equal(state.configuration(state.displayToken), '')
})

test('v2 creation defaults to browse and read per library and submits only explicit per-library grants', async t => {
  const auth = reactive({ currentUserId: 'employee', effectiveTenantId: 42, hasRole: (role: string) => role === 'viewer' })
  const v2Catalog = [
    {
      kb_id: 'mine', title: '我的制度草稿', kind: 'personal', schema_version: 2,
      available_modes: ['hybrid', 'semantic', 'keyword', 'literal'],
      allowed_actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document', 'update_document'],
      rerank_available: true,
    },
    {
      kb_id: 'governed', title: '获准转授的制度', kind: 'published', schema_version: 2,
      available_modes: ['keyword', 'literal'],
      allowed_actions: ['list_documents', 'search_knowledge', 'read_document'],
      rerank_available: false,
    },
    {
      kb_id: 'shared', title: '已共享的个人库', kind: 'personal', read_only: true, schema_version: 2,
      available_modes: ['hybrid', 'keyword'],
      allowed_actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document'],
      rerank_available: true,
    },
  ]
  const requests: unknown[][] = []
  const f = fixture(t).component(new URL('./Connectors.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    './capabilities': capabilities,
    '@/api/personalConnector': {
      listConnections: async () => [],
      listConnectorLibraries: async () => v2Catalog,
      createConnection: async (...args: unknown[]) => { requests.push(args); throw new Error('mock') },
      revokeConnection: async () => {},
    },
  })
  await flush()
  const vm = f.vm
  assert.equal(vm.v2Ready, true)
  vm.open()
  assert.deepEqual(Array.from(vm.picked), [])
  assert.equal(vm.canSave, false)

  for (const id of ['mine', 'governed', 'shared']) {
    assert.deepEqual(Array.from(vm.libraryGrants[id].actions), ['list_documents', 'read_document'])
    assert.deepEqual(Array.from(vm.libraryGrants[id].modes), [])
    assert.equal(vm.libraryGrants[id].allow_rerank, false)
  }
  assert.equal(vm.canUseAction(v2Catalog[0], 'add_document'), true)
  assert.equal(vm.canUseAction(v2Catalog[0], 'update_document'), true)
  assert.equal(vm.canUseAction(v2Catalog[1], 'add_document'), false)
  assert.equal(vm.canUseAction(v2Catalog[2], 'add_document'), false)
  assert.equal(vm.canUseAction(v2Catalog[2], 'update_document'), false)
  assert.deepEqual(Array.from(capabilities.v2ActionOptions, (option: any) => option.key), [
    'list_documents', 'search_knowledge', 'read_document', 'add_document', 'update_document',
  ])
  assert.equal((capabilities.v2ActionKeys as readonly string[]).includes('delete_document'), false)

  vm.app = '内网办公'
  vm.togglePickAll()
  assert.deepEqual(Array.from(vm.picked), ['mine', 'governed', 'shared'])
  assert.equal(vm.canSave, true)
  assert.deepEqual(plain(vm.v2Payload), {
    schema_version: 2,
    app_name: '内网办公',
    libraries: [
      { kb_id: 'mine', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false },
      { kb_id: 'governed', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false },
      { kb_id: 'shared', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false },
    ],
  })

  // Search is granted separately and needs an explicit non-empty mode set.
  vm.setV2Action(v2Catalog[0], 'search_knowledge', true)
  assert.equal(vm.canSave, false)
  assert.equal(vm.footerWarning, '已勾选检索的知识库请至少选择一种检索模式')
  assert.deepEqual(plain(vm.v2Payload.libraries[0]), {
    kb_id: 'mine', actions: ['list_documents', 'search_knowledge', 'read_document'], modes: [], allow_rerank: false,
  })
  // B03 rejects rerank unless at least one authorized mode is indexed (not literal).
  vm.setV2Mode(v2Catalog[0], 'literal', true)
  assert.equal(vm.canSave, true)
  assert.equal(vm.rerankSelectable(v2Catalog[0]), false)
  assert.match(vm.rerankHint(v2Catalog[0]), /字面/)
  vm.setV2Rerank(v2Catalog[0], true)
  assert.equal(vm.libraryGrants.mine.allow_rerank, false)
  vm.setV2Mode(v2Catalog[0], 'literal', false)
  assert.equal(vm.canSave, false)

  vm.setV2Mode(v2Catalog[0], 'hybrid', true)
  vm.setV2Mode(v2Catalog[0], 'keyword', true)
  assert.equal(vm.canSave, true)
  assert.equal(vm.rerankSelectable(v2Catalog[0]), true)
  vm.setV2Rerank(v2Catalog[0], true)
  assert.equal(vm.libraryGrants.mine.allow_rerank, true)

  // Rerank is only submitted when the library actually allows model reranking.
  vm.setV2Action(v2Catalog[1], 'search_knowledge', true)
  vm.setV2Mode(v2Catalog[1], 'keyword', true)
  assert.equal(vm.rerankSelectable(v2Catalog[1]), false)
  vm.setV2Rerank(v2Catalog[1], true)
  assert.equal(vm.libraryGrants.governed.allow_rerank, false)

  // Writes are independent, default off, and unavailable on shared/read-only libraries.
  vm.setV2Action(v2Catalog[0], 'add_document', true)
  assert.deepEqual(Array.from(vm.libraryGrants.mine.actions), [
    'list_documents', 'search_knowledge', 'read_document', 'add_document',
  ])
  vm.setV2Action(v2Catalog[2], 'add_document', true)
  assert.deepEqual(Array.from(vm.libraryGrants.shared.actions), ['list_documents', 'read_document'])

  // Removing the last indexed mode clears rerank instead of leaving a literal-only grant.
  vm.setV2Mode(v2Catalog[0], 'literal', true)
  vm.setV2Mode(v2Catalog[0], 'hybrid', false)
  vm.setV2Mode(v2Catalog[0], 'keyword', false)
  assert.deepEqual(Array.from(vm.libraryGrants.mine.modes), ['literal'])
  assert.equal(vm.libraryGrants.mine.allow_rerank, false)

  // Unchecking search clears dependent modes and rerank so nothing implicit is submitted.
  vm.setV2Action(v2Catalog[0], 'search_knowledge', false)
  assert.deepEqual(Array.from(vm.libraryGrants.mine.modes), [])
  assert.equal(vm.libraryGrants.mine.allow_rerank, false)
  assert.deepEqual(plain(vm.v2Payload.libraries[0]), {
    kb_id: 'mine', actions: ['list_documents', 'read_document', 'add_document'], modes: [], allow_rerank: false,
  })

  await vm.issue()
  assert.equal(requests.length, 1)
  assert.equal(requests[0].length, 1)
  const sent = plain(requests[0][0]) as Record<string, unknown>
  assert.deepEqual(sent, {
    schema_version: 2,
    app_name: '内网办公',
    libraries: [
      { kb_id: 'mine', actions: ['list_documents', 'read_document', 'add_document'], modes: [], allow_rerank: false },
      { kb_id: 'governed', actions: ['list_documents', 'search_knowledge', 'read_document'], modes: ['keyword'], allow_rerank: false },
      { kb_id: 'shared', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false },
    ],
  })
  assert.equal('kb_ids' in sent, false)
  assert.equal('tools' in sent, false)
})

test('v2 creation only offers and accepts libraries marked as schema_version 2', async t => {
  const auth = reactive({ currentUserId: 'employee', effectiveTenantId: 42, hasRole: (role: string) => role === 'viewer' })
  const catalog = [
    {
      kb_id: 'mine', title: '我的制度草稿', kind: 'personal', schema_version: 2,
      available_modes: ['hybrid'], allowed_actions: ['list_documents', 'search_knowledge', 'read_document'], rerank_available: false,
    },
    { kb_id: 'legacy', title: '旧版共享库', kind: 'published' },
  ]
  const f = fixture(t).component(new URL('./Connectors.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    './capabilities': capabilities,
    '@/api/personalConnector': {
      listConnections: async () => [],
      listConnectorLibraries: async () => catalog,
      createConnection: async () => { throw new Error('mock') },
    },
  })
  await flush()
  const vm = f.vm
  assert.equal(vm.v2Ready, true)
  assert.equal(vm.v2Libraries.length, 1)
  assert.equal(vm.excludedLegacyCount, 1)
  vm.open()
  vm.app = '内网办公'
  vm.togglePickAll()
  assert.deepEqual(Array.from(vm.picked), ['mine'])
  assert.equal(vm.canSave, true)
  vm.picked = ['mine', 'legacy']
  assert.equal(vm.canSave, false)
  assert.deepEqual(Array.from(vm.v2Payload.libraries, (item: any) => item.kb_id), ['mine'])
  vm.picked = ['legacy']
  assert.equal(vm.canSave, false)
})

test('v2 libraries without allowed_actions fall back to the minimal browse and read grant', async t => {
  const auth = reactive({ currentUserId: 'employee', effectiveTenantId: 42, hasRole: (role: string) => role === 'viewer' })
  const minimal = {
    kb_id: 'minimal', title: '未披露可用动作的库', kind: 'personal', schema_version: 2,
    available_modes: ['hybrid', 'keyword'], rerank_available: true,
  }
  const f = fixture(t).component(new URL('./Connectors.vue', import.meta.url), {
    '@/stores/auth': { useAuthStore: () => auth },
    './capabilities': capabilities,
    '@/api/personalConnector': {
      listConnections: async () => [],
      listConnectorLibraries: async () => [minimal],
      createConnection: async () => { throw new Error('mock') },
    },
  })
  await flush()
  const vm = f.vm
  vm.open()
  assert.equal(vm.canUseAction(minimal, 'list_documents'), true)
  assert.equal(vm.canUseAction(minimal, 'read_document'), true)
  assert.equal(vm.canUseAction(minimal, 'search_knowledge'), false)
  assert.equal(vm.canUseAction(minimal, 'add_document'), false)
  assert.equal(vm.canUseAction(minimal, 'update_document'), false)
  assert.deepEqual(Array.from(vm.libraryGrants.minimal.actions), ['list_documents', 'read_document'])
  assert.deepEqual(Array.from(vm.libraryGrants.minimal.modes), [])
  assert.equal(vm.libraryGrants.minimal.allow_rerank, false)
  vm.app = '内网办公'
  vm.picked = ['minimal']
  assert.equal(vm.canSave, true)
  vm.setV2Action(minimal, 'search_knowledge', true)
  vm.setV2Action(minimal, 'add_document', true)
  assert.deepEqual(Array.from(vm.libraryGrants.minimal.actions), ['list_documents', 'read_document'])
  assert.deepEqual(plain(vm.v2Payload), {
    schema_version: 2,
    app_name: '内网办公',
    libraries: [{ kb_id: 'minimal', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false }],
  })
})

test('v2 connection display keeps stored intent alongside live availability and shared read-only state', () => {
  const granted = capabilities.describeConnectionGrant({
    kind: 'personal', read_only: false,
    actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document'],
    modes: ['hybrid', 'semantic'],
    allow_rerank: true,
    allowed_actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document'],
    available_modes: ['hybrid', 'keyword'],
  })
  assert.equal(granted.readOnly, false)
  assert.equal(granted.actionsRestricted, false)
  assert.equal(granted.modesRestricted, true)
  assert.deepEqual(granted.effectiveModes, ['hybrid'])
  assert.deepEqual(granted.effectiveModeLabels, ['混合'])
  assert.equal(granted.rerankAvailable, true)

  const shared = capabilities.describeConnectionGrant({
    kind: 'personal', read_only: true,
    actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document'],
    modes: ['hybrid'],
    allow_rerank: true,
  })
  assert.equal(shared.readOnly, true)
  assert.equal(shared.readOnlyLabel, '已共享 · 只读')
  assert.deepEqual(shared.effectiveActions, ['list_documents', 'search_knowledge', 'read_document'])
  assert.equal(shared.actionsRestricted, true)

  const stale = capabilities.describeConnectionGrant({
    kind: 'published',
    actions: ['list_documents', 'search_knowledge', 'read_document'],
    modes: ['hybrid'],
    allow_rerank: true,
    allowed_actions: ['list_documents', 'read_document'],
    available_modes: ['hybrid'],
  })
  assert.equal(stale.readOnly, true)
  assert.equal(stale.readOnlyLabel, '共享资料 · 只读')
  assert.deepEqual(stale.effectiveActions, ['list_documents', 'read_document'])
  assert.deepEqual(stale.effectiveModes, [])
  assert.equal(stale.modesRestricted, true)
  assert.equal(stale.rerankRestricted, true)
  assert.equal(stale.rerankAvailable, false)
  const literalOnly = capabilities.describeConnectionGrant({
    kind: 'published',
    actions: ['list_documents', 'search_knowledge', 'read_document'],
    modes: ['literal'],
    allow_rerank: true,
    allowed_actions: ['list_documents', 'search_knowledge', 'read_document'],
    available_modes: ['literal'],
  })
  assert.equal(literalOnly.allowRerank, true)
  assert.equal(literalOnly.rerankAvailable, false)
  assert.equal(literalOnly.rerankRestricted, true)
  assert.equal(capabilities.normalizeV2Grant({
    kind: 'personal', schema_version: 2, available_modes: ['literal'], allowed_actions: ['search_knowledge'], rerank_available: true,
  }, { actions: ['search_knowledge'], modes: ['literal'], allow_rerank: true }).allow_rerank, false)
  assert.equal(capabilities.rerankAllowedV2({
    kind: 'personal', schema_version: 2, available_modes: ['hybrid', 'literal'], allowed_actions: ['search_knowledge'], rerank_available: true,
  }, { actions: ['search_knowledge'], modes: ['literal'], allow_rerank: false }), false)
  assert.equal(capabilities.rerankAllowedV2({
    kind: 'personal', schema_version: 2, available_modes: ['hybrid', 'literal'], allowed_actions: ['search_knowledge'], rerank_available: true,
  }, { actions: ['search_knowledge'], modes: ['hybrid', 'literal'], allow_rerank: false }), true)
  assert.equal(capabilities.isValidV2Grant({ actions: ['search_knowledge'], modes: ['literal'], allow_rerank: true }), false)
  assert.equal(capabilities.describeV2Grant({ actions: ['search_knowledge'], modes: ['literal'], allow_rerank: true }), '检索；模式：字面')
  assert.equal(capabilities.describeV2Grant({ actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false }), '浏览、阅读')
  assert.equal(capabilities.describeV2Grant({
    actions: ['list_documents', 'search_knowledge', 'read_document', 'add_document'],
    modes: ['hybrid', 'keyword'],
    allow_rerank: true,
  }), '浏览、检索、阅读、新建草稿；模式：混合、关键词；重排（送模）')
})

test('personalConnector keeps legacy entries and serializes explicit v2 connection requests', async t => {
  const calls: { url: string; body: any }[] = []
  let failPath = false
  const request = {
    get: async () => ({ success: true, data: [] }),
    post: async (url: string, body: any) => {
      calls.push({ url, body })
      if (url.endsWith('/connections')) {
        const id = body?.schema_version === 2 ? 'v2-connection' : 'legacy-connection'
        return {
          success: true,
          data: {
            connection: { id, app_name: body.app_name },
            path: failPath ? '/wrong-path' : '/bank-mcp/' + id,
            token: 'bkg_token',
          },
        }
      }
      return {
        success: true,
        data: {
          grant: { id: 'legacy-grant', kb_id: body.kb_id, app_name: body.app_name, tools: body.tools, expires_at: '2099-01-01T00:00:00Z' },
          path: '/bank-mcp/legacy-grant',
          token: 'bkg_token',
        },
      }
    },
    del: async () => ({ success: true }),
  }
  const source = readFileSync(new URL('../../api/personalConnector.ts', import.meta.url), 'utf8')
  const api = fixture(t).evaluate(source, { '@/utils/request': request })

  const books = [{ kb_id: 'mine', actions: ['list_documents', 'read_document'], modes: [], allow_rerank: false }]
  const v2 = await api.createConnection({ schema_version: 2, app_name: '新版应用', libraries: books })
  assert.equal(v2.connection.id, 'v2-connection')
  assert.equal(v2.path, '/bank-mcp/v2-connection')
  assert.deepEqual(plain(calls[0]), {
    url: '/api/v1/bank/connector-grants/connections',
    body: { schema_version: 2, app_name: '新版应用', libraries: books },
  })
  assert.deepEqual(Object.keys(plain(calls[0]).body), ['schema_version', 'app_name', 'libraries'])
  assert.deepEqual(Object.keys(plain(calls[0]).body.libraries[0]), ['kb_id', 'actions', 'modes', 'allow_rerank'])

  const legacy = await api.createConnection('旧版应用', ['mine'], ['list_documents'])
  assert.equal(legacy.connection.id, 'legacy-connection')
  assert.deepEqual(plain(calls[1]), {
    url: '/api/v1/bank/connector-grants/connections',
    body: { app_name: '旧版应用', kb_ids: ['mine'], tools: ['list_documents'] },
  })
  assert.deepEqual(Object.keys(plain(calls[1]).body), ['app_name', 'kb_ids', 'tools'])

  const single = await api.createPersonalGrant('mine', '旧单库应用', ['read_document'])
  assert.equal(single.grant.id, 'legacy-grant')
  assert.deepEqual(plain(calls[2].body), { kb_id: 'mine', app_name: '旧单库应用', tools: ['read_document'], scope_kind: 'personal' })

  failPath = true
  await assert.rejects(
    () => api.createConnection({ schema_version: 2, app_name: '新版应用', libraries: books }),
    /未取得连接信息/,
  )
})
