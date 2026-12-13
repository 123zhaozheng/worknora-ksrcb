import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
import * as capabilities from './capabilities.ts'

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
