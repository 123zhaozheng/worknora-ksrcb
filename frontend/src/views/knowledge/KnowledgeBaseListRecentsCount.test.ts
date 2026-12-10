import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive,ref} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
test('library rows reflect readable projections and recents never reveal a revoked book',async t=>{
 const route=reactive({query:{scope:'all',q:''}}),auth=reactive({currentUserId:'me',effectiveTenantId:7,hasRole:()=>true})
 const stale={id:'gone',name:'Gone'},native=[{id:'p',name:'Personal',creator_id:'me'},{id:'g',name:'Stale native name',creator_id:'me'}]
 let granted=true
 const {vm}=fixture(t).component(new URL('./KnowledgeBaseList.vue',import.meta.url),{
  'vue-router':{useRoute:()=>route,useRouter:()=>({replace:()=>{}})},'tdesign-vue-next':{},'@/stores/auth':{useAuthStore:()=>auth},'@/stores/ui':{useUIStore:()=>({})},'@/stores/chatResources':{useChatResourcesStore:()=>({})},
  '@/api/knowledge-base':{listKnowledgeBases:async()=>({success:true,data:native})},
  '@/api/organization':{listSharedKnowledgeBases:async()=>({success:true,data:[{knowledge_base:{id:'s',name:'Granted'},permission:'viewer'}]})},
  '@/api/bankControlled':{controlledHttpStatus:()=>403,getMatchedControlledScope:async()=>({identity:{department:{id:'m'}},workspaces:[{kb_id:'d',name:'Dept',department:{id:'m'}}]}),getBankReadingCatalog:async()=>granted?[{kb_id:'g',title:'Released'}]:[]},
  '@/composables/useResourcePins':{useResourcePins:()=>({isFavorite:()=>false,recents:ref([{type:'kb',id:'g',ts:3},{type:'kb',id:stale.id,ts:1}])})},
  '@/components/settings/useConfirmDelete':{useConfirmDelete:()=>()=>{}},
 })
 await flush();assert.equal(vm.rows.length,4)
 assert.equal(vm.rows.find((r:any)=>r.id==='g').target,'grantedLibraryReader')
 assert.equal(vm.rows.find((r:any)=>r.id==='s').edit,false)
 route.query.scope='mine';assert.deepEqual(Array.from(vm.visible,(r:any)=>r.id),['p'])
 route.query.scope='recents';assert.deepEqual(Array.from(vm.visible,(r:any)=>r.id),['g'])
 native.pop();granted=false;await vm.load();assert.equal(vm.visible.length,0)
 route.query.scope='granted';assert.deepEqual(Array.from(vm.visible,(r:any)=>r.id),['s'])
})
