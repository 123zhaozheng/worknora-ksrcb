import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
import * as capabilities from './capabilities.ts'

const libraries=[
  {kb_id:'mine',title:'我的制度草稿',kind:'personal'},
  {kb_id:'governed',title:'获准转授的制度',kind:'published'},
]

test('one connection covers every visible library by default and maps capabilities per kind',async t=>{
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
  assert.deepEqual(Array.from(f.vm.picked),['mine','governed'])
  assert.equal(f.vm.allPicked,true)
  assert.deepEqual(Array.from(f.vm.caps),['browse','search','read'])
  assert.equal(f.vm.canSave,false)
  f.vm.app='内网办公'
  assert.equal(f.vm.canSave,true)
  assert.deepEqual(Array.from(f.vm.tools),['list_documents','list_published_documents','grep_chunks','search_published','read_document','read_published_excerpt'])

  // Only a department library: draft capabilities are not offered and no personal tools are sent.
  f.vm.picked=['governed']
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
})
