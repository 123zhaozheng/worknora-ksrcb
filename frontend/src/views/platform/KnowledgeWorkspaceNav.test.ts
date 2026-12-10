import assert from 'node:assert/strict'
import test from 'node:test'
import { reactive } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import { isLibraryRoute } from './libraryRoutes.ts'

test('library and connectors never use the legacy agent frame', () => {
  for (const route of ['knowledgeBaseList','knowledgeBaseDetail','controlledKnowledgeWorkspace','connectors','settings']) {
    assert.equal(isLibraryRoute(route), true, route)
  }
  assert.equal(isLibraryRoute('chat'), false)
})

test('shelf groups only verified visible libraries, deduplicates shares and clears on identity change', async t => {
  const auth = reactive({currentUserId:'employee-A',effectiveTenantId:1,hasRole:()=>true})
  let settle: (()=>void) | undefined
  const resources = reactive({
    validKnowledgeBases:[], // Neither library has a model yet.
    rawKnowledgeBases:[
      {id:'a',name:'My manual',creator_id:'employee-A'},
      {id:'b',name:'Department archive',creator_id:'employee-B'},
    ],
    ensureKnowledgeBases: () => new Promise<void>(resolve => {settle = resolve}),
  })
  const orgs = reactive({sharedKnowledgeBases:[
    {knowledge_base:{id:'a',name:'Duplicate share'}},
    {knowledge_base:{id:'c',name:'Shared manual'}},
  ]})
  const f = fixture(t).component(new URL('./KnowledgeWorkspaceNav.vue',import.meta.url), {
    'vue-router':{ useRoute: () => ({name:'knowledgeBaseList',query:{},params:{}}) },
    'vue-i18n':{useI18n:()=>({t:(key:string)=>key})},
    '@/stores/auth':{useAuthStore:()=>auth}, '@/stores/ui':{useUIStore:()=>({})},
    '@/stores/chatResources':{useChatResourcesStore:()=>resources}, '@/stores/organization':{useOrganizationStore:()=>orgs},
    '@/composables/useResourcePins':{useResourcePins:()=>({})},
  }, {compact:false})
  const ids = () => JSON.parse(JSON.stringify(f.vm.groups.map((g:{id:string;rows:{id:string}[]})=>[g.id,g.rows.map(k=>k.id)])))
  assert.deepEqual(ids(), [])
  settle!(); await flush()
  assert.deepEqual(ids(), [['mine',['a']],['workspace',['b']],['shared',['c']]])
  f.vm.filter = 'MANUAL'
  assert.deepEqual(ids(), [['mine',['a']],['shared',['c']]])
  auth.effectiveTenantId = 2
  assert.deepEqual(ids(), [])
  resources.rawKnowledgeBases=[]; orgs.sharedKnowledgeBases=[]; settle!(); await flush()
  assert.deepEqual(ids(), [])
})
