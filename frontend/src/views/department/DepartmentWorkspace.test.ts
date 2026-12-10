import test from 'node:test'
import assert from 'node:assert/strict'
import { reactive, ref } from 'vue'
import { fixture, flush } from '../../test-utils/vueFixture.ts'
import { isLibraryRoute } from '../platform/libraryRoutes.ts'

const who = {tenant_id:7,employee:true,administrator:false,department:{id:'ops',name:'运营管理部'},department_administrator:false}
const labels={local:'本部门',cross:'跨部门授权',other:'其他授权',denied:'denied',failed:'failed',created:'created',renamed:'renamed',granted:'granted',revoked:'revoked'}
const nav={useDepartmentLabels:()=>ref(labels)}
const state=()=>reactive({currentUserId:'u1',effectiveTenantId:7})
const dept=(extra={})=>({department:who.department,revision:7,libraries:[{kb_id:'kb',name:'Credit',can_rename:true}],members:[{employee_id:'u2',name:'Lin'}],...extra})
const page=new URL('./DepartmentWorkspace.vue',import.meta.url)
const mgmt=new URL('./DepartmentManagement.vue',import.meta.url)
const http=(e:any)=>e?.status
function dependencies(auth:ReturnType<typeof state>, whoami:Function, list:Function, workspaces:Function, query:Record<string,string>={}) {
  return {
    'vue-router':{useRoute:()=>({query}),useRouter:()=>({})},
    '@/stores/auth':{useAuthStore:()=>auth}, './labels':nav,'./bankAffiliation':{approvedDepartment:async()=>undefined},
    '@/api/bankControlled':{controlledHttpStatus:http,getControlledIdentity:whoami,getControlledWorkspaces:workspaces},
    '@/api/bankDepartment':{getDepartmentLibraries:list},
  }
}
test('department route belongs to the native library frame',()=>assert.equal(isLibraryRoute('departmentWorkspace'),true))
test('native policy admin alone cannot see the department admin tab or send its list request',async t=>{
  let calls=0
  const {vm}=fixture(t).component(page,dependencies(state(),async()=>({...who,administrator:true}),async()=>{calls++;return dept()},async()=>[
    {kb_id:'kb1',name:'risk',department:{id:'ops'}},{kb_id:'kb2',name:'risk 2',cross_department:true,department:{id:'review'}},
  ]))
  await flush(); assert.equal(vm.canManage,false); assert.equal(vm.tab,'access'); assert.equal(calls,0); assert.equal(vm.state,'ready')
  assert.deepEqual(Array.from(vm.groups,(g:any)=>g.name),['本部门','跨部门授权'])
  vm.query='risk 2'; assert.deepEqual(Array.from(vm.groups,(g:any)=>g.rows[0].kb_id),['kb2'])
})
test('department admin gets scoped management inventory, independent of document access',async t=>{
  let reads=0
  const {vm}=fixture(t).component(page,dependencies(state(),async()=>({...who,department_administrator:true}),async()=>dept(),async()=>{reads++;return []}))
  await flush(); assert.equal(vm.canManage,true); assert.equal(vm.tab,'admin'); assert.equal(vm.managed.libraries[0].kb_id,'kb')
  assert.equal(vm.groups.length,0); assert.equal(reads,0)
})
test('department mismatch and out-of-tenant identity never display a management list',async t=>{
  const auth=state(), {vm}=fixture(t).component(page,dependencies(auth,async()=>({...who,department_administrator:true}),
    async()=>dept({department:{id:'elsewhere'}}),async()=>[]))
  await flush(); assert.equal(vm.state,'denied'); assert.equal(vm.managed,undefined)
  auth.effectiveTenantId=9; await flush(); assert.equal(vm.state,'denied'); assert.equal(vm.identity,undefined)
})
test('stale identity or component responses cannot reappear after tenant change',async t=>{
  let resolve!:Function
  const auth=state(), {vm}=fixture(t).component(page,dependencies(auth,()=>auth.effectiveTenantId===7?Promise.resolve({...who,department_administrator:true}):Promise.resolve({...who,tenant_id:9,employee:false}),
    ()=>new Promise(r=>{resolve=r}),async()=>[]))
  await flush(); auth.effectiveTenantId=9; await flush()
  resolve(dept()); await flush(); assert.equal(vm.state,'denied'); assert.equal(vm.managed,undefined); assert.equal(vm.identity,undefined)
})
test('admin readers and names require positive actions and the server-reported revision',async t=>{
  const calls:any[]=[], api={getDepartmentReaders:async()=>({revision:7,employee_ids:['u2']}),
    setDepartmentReader:async(...args:any[])=>{calls.push(args.slice(0,4));return {revision:8,kb_id:'kb'}},
    setDepartmentLibraryName:async(...args:any[])=>{calls.push(args.slice(0,3));return {revision:8,kb_id:'kb'}}}
  const catalog=dept({members:[{employee_id:'u1'},{employee_id:'u2'}]})
  const {vm}=fixture(t).component(mgmt,{'./labels':nav,'@/api/bankControlled':{controlledHttpStatus:http},'@/api/bankDepartment':api},{catalog,query:'',self:'u1'})
  await vm.open({kind:'readers',row:catalog.libraries[0]},{currentTarget:null}); assert.equal(vm.members.length,1)
  vm.member='u1'; await vm.save(); assert.equal(calls.length,0)
  vm.member='u2'; assert.equal(vm.wasAssigned,true); await vm.save(); assert.deepEqual(Array.from(calls[0]),['kb','u2',false,7])
  await vm.open({kind:'rename',row:catalog.libraries[0]},{currentTarget:null});assert.equal(vm.validName,false)
  vm.field='a'.repeat(81);assert.equal(vm.validName,false);vm.field='  改名  ';await vm.save();assert.deepEqual(Array.from(calls[1]),['kb','改名',7])
})
test('stale reader assignments or rejected write never silently retry',async t=>{
  let writes=0
  const api={getDepartmentReaders:async()=>({revision:8,employee_ids:['u2']}),setDepartmentLibraryName:async()=>{writes++;throw {status:409}}}
  const catalog=dept(), {vm}=fixture(t).component(mgmt,{ './labels':nav,'@/api/bankControlled':{controlledHttpStatus:http},'@/api/bankDepartment':api},{catalog,query:'',self:'u1'})
  await vm.open({kind:'readers',row:catalog.libraries[0]},{currentTarget:null}); assert.equal(vm.problem,'conflict'); assert.equal(vm.assignments,undefined)
  vm.close();await vm.open({kind:'create'},{currentTarget:null});vm.field='New';await vm.save();assert.equal(vm.problem,'conflict')
  await vm.save();assert.equal(writes,1)
})

test('approved enrollment sees only individually released libraries without native directory role or administration',async t=>{
  const deps=dependencies(state(),async()=>{throw {status:404}},()=>{throw Error('must not open admin')},()=>{throw Error('must not list native workspaces')}) as any
  deps['./bankAffiliation']={approvedDepartment:async()=>who.department}
  deps['@/api/bankControlled'].getBankReadingCatalog=async()=>[{kb_id:'book',title:'规章（测试）',controlled:true}]
  const {vm}=fixture(t).component(page,deps);await flush()
  assert.equal(vm.state,'ready');assert.equal(vm.canManage,false);assert.equal(vm.currentDepartment.id,'ops');assert.equal(vm.published[0].kb_id,'book');assert.equal(vm.workspaces.length,0)
})
