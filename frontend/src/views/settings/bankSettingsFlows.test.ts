import assert from 'node:assert/strict'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
import {bankSection,bankSections} from './bankNavigation'
const directory=new URL('./BankDirectory.vue',import.meta.url), access=new URL('../department/PublishedAccess.vue',import.meta.url), shell=new URL('./Settings.vue',import.meta.url)
const status={'@/api/bankControlled':{controlledHttpStatus:(e:any)=>e?.status}}
const catalogue={departments:[{id:'d',name:'模拟部门'}],libraries:[{kb_id:'book',name:'模拟制度',department_id:'d',department_name:'模拟部门'}]}
const candidates=[{user_id:'u',name:'模拟员工',assigned:false}]
test('verified current browser administrator, not a local role flag, selects a settings section',async t=>{
  const route=reactive({path:'/platform/settings',query:{section:'bank-departments',tab:'obsolete'}})
  const auth=reactive({currentUserId:'admin',effectiveTenantId:1,isSystemAdmin:true})
  let returned:any,resolve!:Function
  const history:any[]=[]
  const {vm}=fixture(t).component(shell,{
    '@/stores/ui':{useUIStore:()=>({})},'@/stores/auth':{useAuthStore:()=>auth},
    '@/api/auth':{getCurrentUser:()=>new Promise(r=>{resolve=r})},
    '@/composables/useModalShell':{useModalShell:()=>({})},'./bankNavigation':{bankSection,bankSections},
    'vue-router':{useRoute:()=>route,useRouter:()=>({replace:(r:any)=>history.push(r)})},
  })
  assert.equal(vm.isAdmin,false);assert.equal(vm.section,'userprofile');assert.equal(history.length,0)
  returned={success:true,data:{user:{id:'admin',is_system_admin:true}}};resolve(returned);await flush()
  assert.equal(vm.section,'bank-departments');assert.equal(history.at(-1).query.tab,undefined)
  auth.currentUserId='employee';await flush();assert.equal(vm.isAdmin,false)
  resolve(returned);await flush();assert.equal(vm.section,'userprofile')
  auth.isSystemAdmin=false;await flush();assert.equal(vm.items.length,1)
})
test('employee admin deep link never initiates privileged REST requests',async t=>{
  const calls:any[]=[],route={path:'/platform/settings',query:{section:'parser'}}
  const {vm}=fixture(t).component(shell,{
    '@/stores/ui':{useUIStore:()=>({})},'@/stores/auth':{useAuthStore:()=>({currentUserId:'u',effectiveTenantId:1,isSystemAdmin:false})},
    '@/api/auth':{getCurrentUser:()=>{throw new Error('Should not verify admin controls for ordinary employee')}},
    '@/composables/useModalShell':{useModalShell:()=>({})},'./bankNavigation':{bankSection,bankSections},
    'vue-router':{useRoute:()=>route,useRouter:()=>({replace:(r:any)=>calls.push(r)})},
  })
  assert.equal(vm.section,'userprofile');assert.equal(calls[0].query.section,'userprofile')
})
test('department add is acknowledged only after write then fresh listing; 403 invalidates controls',async t=>{
  const names:string[]=[];let allowed=true
  const api={bankDirectory:async()=>{if(!allowed)throw {status:403};return {departments:names.map(name=>({id:'d',name,enabled:true})),enrollments:[]}},createDepartment:async(n:string)=>{names.push(n)}}
  const {vm}=fixture(t).component(directory,{...status,'@/api/bankDirectory':api});await flush()
  vm.name='  信贷（测试）  ';vm.add();await flush()
  assert.equal(names[0],'信贷（测试）');assert.equal(vm.departments[0].name,names[0]);assert.equal(vm.notice,'部门已新增。')
  allowed=false;await vm.load();assert.equal(vm.denied,true);assert.equal(vm.departments.length,0)
  vm.name='禁止';vm.add();await flush();assert.equal(names.length,1)
})
test('published readers use server-returned member/revision and reject an unknown selection',async t=>{
  const writes:any[]=[], rows=candidates.map(x=>({...x}));let version=4
  const api={catalog:async()=>catalogue,assignments:async()=>({revision:version,candidates:rows.map(x=>({...x}))}),
    assign:async(...args:any[])=>{writes.push(args.slice(0,4));rows[0].assigned=args[2];version++}}
  const {vm}=fixture(t).component(access,{...status,'@/api/enrolledLibraries':api},{libraryId:'book'});await flush()
  vm.member='x';await vm.save();assert.equal(writes.length,0)
  vm.member='u';await vm.save();assert.deepEqual(Array.from(writes[0]),['book','u',true,4]);assert.equal(vm.member,'')
  vm.member='u';await vm.save();assert.deepEqual(Array.from(writes[1]),['book','u',false,5]);assert.equal(vm.readers.revision,6)
})
test('unauthorized library never lists readers and stale revision never retries silently',async t=>{
  let listings=0,writes=0
  const api={catalog:async()=>catalogue,assignments:async()=>{listings++;return {revision:4,candidates}},
    assign:async()=>{writes++;throw {status:409}}}
  const f=fixture(t);const outsider=f.component(access,{...status,'@/api/enrolledLibraries':api},{libraryId:'other'})
  await flush();assert.equal(listings,0);assert.ok(outsider.vm.error);assert.equal(outsider.vm.list,undefined)
  const {vm}=f.component(access,{...status,'@/api/enrolledLibraries':api},{libraryId:'book'})
  await flush();vm.member='u';await vm.save();assert.match(vm.error,/刷新/);assert.equal(vm.readers,undefined);await vm.save();assert.equal(writes,1)
})
test('library creation is limited to server-listed departments and unavailable in per-library mode',async t=>{
  const writes:any[]=[],api={catalog:async()=>catalogue,assignments:async()=>({revision:1,candidates:[]}),create:async(...a:any[])=>{writes.push(a.slice(0,2))}}
  const f=fixture(t),{vm}=f.component(access,{...status,'@/api/enrolledLibraries':api})
  await flush();vm.name=' 章程 ';vm.dept='foreign';await vm.create();assert.equal(writes.length,0)
  vm.dept='d';await vm.create();assert.deepEqual(Array.from(writes[0]),['d','章程'])
  const scoped=f.component(access,{...status,'@/api/enrolledLibraries':api},{libraryId:'book'});await flush();scoped.vm.name='隐藏';await scoped.vm.create();assert.equal(writes.length,1)
})
