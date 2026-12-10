import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'

const personalKB={id:'mine',name:'我的制度草稿',creator_id:'employee',tenant_id:42,type:'document'}
const publishedTools={list_published_documents:'列出已发布资料',search_published:'检索已发布资料',read_published_excerpt:'读取发布片段'}

for (const contributor of [false,true]) test('separate personal and governed connector permissions for '+(contributor?'contributor':'viewer'),async t=>{
  const auth=reactive({currentUserId:'employee',effectiveTenantId:42,hasRole:(role:string)=>role==='viewer'||(role==='contributor'&&contributor)})
  const requests:{kb:string;name:string;tools:string[];scope:string}[]=[]
  let personalFetch=0
  const f=fixture(t).component(new URL('./PersonalConnectorGrants.vue',import.meta.url),{
    '@/stores/auth':{useAuthStore:()=>auth},
    '@/api/knowledge-base':{listKnowledgeBases:async()=>{personalFetch++;return {success:true,data:[personalKB,{...personalKB,id:'foreign',creator_id:'colleague'}]}}},
    '@/api/personalConnector':{readTools:{list_documents:'列出文档'},writeTools:{add_document:'添加草稿'},publishedTools,
      listPersonalGrants:async()=>[],eligiblePublishedLibraries:async()=>[{kb_id:'governed',title:'获准转授的制度'}],
      createPersonalGrant:async(kb:string,name:string,tools:string[],scope:string)=>{requests.push({kb,name,tools:[...tools],scope});throw new Error('controlled mock return')}}
  })
  await flush()
  assert.equal(personalFetch,contributor?1:0)
  f.vm.open()
  assert.equal(f.vm.scope,contributor?'personal':'published')
  assert.equal(f.vm.library,contributor?'mine':'governed')
  if(contributor){f.vm.selected=['add_document'];f.vm.setScope('published')}
  assert.equal(f.vm.library,'governed')
  assert.deepEqual(Array.from(f.vm.selected),[])
  assert.deepEqual(Array.from(f.vm.candidates,(x:any)=>x.id),['governed'])
  assert.deepEqual(Object.keys(f.vm.toolGroups[0].tools),Object.keys(publishedTools))
  assert.equal(f.vm.toolGroups.length,1)
  f.vm.app='内网办公';assert.equal(f.vm.canSave,false)
  f.vm.selected=['search_published'];await f.vm.issue()
  assert.deepEqual(requests,[{kb:'governed',name:'内网办公',tools:['search_published'],scope:'published'}])
  f.vm.setScope('personal');assert.deepEqual(Array.from(f.vm.selected),[])
  assert.deepEqual(Array.from(f.vm.candidates,(x:any)=>x.id),contributor?['mine']:[])
})
