import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import {reactive} from 'vue'
import {fixture,flush} from '../../test-utils/vueFixture.ts'
import {bankSection,bankSections,BANK_GROUP_LABEL} from './bankNavigation'
const shell=new URL('./Settings.vue',import.meta.url)
const registration=new URL('./bank/RegistrationSettings.vue',import.meta.url)
const departments=new URL('./bank/DepartmentSettings.vue',import.meta.url)
const detail=new URL('../approvals/ApprovalDetail.vue',import.meta.url)
const i18n={'vue-i18n':{useI18n:()=>({t:(k:string)=>k})}}
const toasts:string[]=[]
const tdesign={'tdesign-vue-next':{MessagePlugin:{success:(m:string)=>toasts.push('ok:'+m),error:(m:string)=>toasts.push('err:'+m),warning:(m:string)=>toasts.push('warn:'+m),info:()=>{}},DialogPlugin:{confirm:()=>({destroy(){}})}}}
const nav={'./bankNavigation':{bankSection,bankSections,BANK_GROUP_LABEL}}
const settings={registration_requires_approval:true,approver_rule:'department_first',escalate_after_days:3,plaza_max_level:'read',plaza_watermark:true,department_default_level:'read'}
const registrationSource=readFileSync(registration,'utf8')

test('verified current browser administrator, not a local role flag, selects a settings section',async t=>{
  const route=reactive({path:'/platform/settings',query:{section:'bank-registration',tab:'obsolete'}})
  const auth=reactive({currentUserId:'admin',effectiveTenantId:1,isSystemAdmin:true})
  let returned:any,resolve!:Function
  const history:any[]=[]
  const {vm}=fixture(t).component(shell,{...i18n,...nav,
    '@/stores/ui':{useUIStore:()=>({})},'@/stores/auth':{useAuthStore:()=>auth},
    '@/api/auth':{getCurrentUser:()=>new Promise(r=>{resolve=r})},
    '@/composables/useModalShell':{useModalShell:()=>({})},
    'vue-router':{useRoute:()=>route,useRouter:()=>({beforeEach:()=>()=>{},replace:(r:any)=>history.push(r)})},
  })
  assert.equal(vm.isAdmin,false);assert.equal(vm.section,'userprofile');assert.equal(history.length,0)
  returned={success:true,data:{user:{id:'admin',is_system_admin:true}}};resolve(returned);await flush()
  assert.equal(vm.section,'bank-registration');assert.equal(history.at(-1).query.tab,undefined)
  auth.currentUserId='employee';await flush();assert.equal(vm.isAdmin,false)
  resolve(returned);await flush();assert.equal(vm.section,'userprofile')
  auth.isSystemAdmin=false;await flush();assert.equal(vm.items.length,1)
})

test('employee admin deep link never initiates privileged REST requests',async t=>{
  const calls:any[]=[],route={path:'/platform/settings',query:{section:'bank-members'}}
  const {vm}=fixture(t).component(shell,{...i18n,...nav,
    '@/stores/ui':{useUIStore:()=>({})},'@/stores/auth':{useAuthStore:()=>({currentUserId:'u',effectiveTenantId:1,isSystemAdmin:false})},
    '@/api/auth':{getCurrentUser:()=>{throw new Error('Should not verify admin controls for ordinary employee')}},
    '@/composables/useModalShell':{useModalShell:()=>({})},
    'vue-router':{useRoute:()=>route,useRouter:()=>({beforeEach:()=>()=>{},replace:(r:any)=>calls.push(r)})},
  })
  assert.equal(vm.section,'userprofile');assert.equal(calls[0].query.section,'userprofile')
})

test('all nine settings panels retain the same outer shell during verification and page switches', async t => {
  const route = reactive({path:'/platform/settings',query:{section:'models'}})
  const auth = reactive({currentUserId:'admin',effectiveTenantId:1,isSystemAdmin:true})
  let answer!: Function
  const {vm}=fixture(t).component(shell,{...i18n,...nav,
    '@/stores/ui':{useUIStore:()=>({})},'@/stores/auth':{useAuthStore:()=>auth},
    '@/api/auth':{getCurrentUser:()=>new Promise(r=>{answer=r})},
    '@/composables/useModalShell':{useModalShell:()=>({})},
    'vue-router':{useRoute:()=>route,useRouter:()=>({beforeEach:()=>()=>{},replace:()=>{}})},
  })
  assert.equal(vm.shellClass,'bank-settings-overlay')
  assert.equal(vm.section,'userprofile')
  answer({success:true,data:{user:{id:'admin',is_system_admin:true}}})
  await flush()
  for (const item of bankSections(true)) {
    route.query.section = item.key
    await flush()
    assert.equal(vm.section,item.key)
    assert.equal(vm.shellClass,'bank-settings-overlay')
  }
  route.query.section='models'
  auth.effectiveTenantId=2
  await flush()
  assert.equal(vm.section,'userprofile')
  assert.equal(vm.items.length,1)
  answer({success:true,data:{user:{id:'admin',is_system_admin:false}}})
  await flush()
  assert.equal(vm.section,'userprofile')
  assert.equal(vm.items.length,1)
  assert.equal(vm.shellClass,'bank-settings-overlay')
})

test('registration settings save only when dirty and adopt the server reply',async t=>{
  const writes:any[]=[];let fail=false
  const api={bankSpace:{admin:{settings:async()=>({...settings}),departments:async()=>[{id:'d',name:'信息科技部',enabled:true,member_count:3,admins:[]}],
    saveSettings:async(body:any)=>{if(fail)throw {status:500,message:'boom'};writes.push(body);return {...body}}}}}
  const {vm}=fixture(t).component(registration,{...i18n,...tdesign,'@/api/bankSpace':api});await flush()
  assert.equal(vm.dirty,false);assert.equal(vm.withoutAdmin.length,1)
  await vm.save();assert.equal(writes.length,0)
  vm.draft.plaza_max_level='download';assert.equal(vm.dirty,true)
  fail=true;await vm.save();assert.equal(vm.dirty,true);assert.equal(writes.length,0)
  fail=false;await vm.save();assert.equal(writes[0].plaza_max_level,'download');assert.equal(vm.dirty,false)
  vm.draft.escalate_after_days=7;vm.reset();assert.equal(vm.dirty,false);assert.equal(vm.draft.escalate_after_days,3)
})

test('registration settings keep the draft on failed slow save and retry successfully',async t=>{
  let rejectWrite!:(reason?:unknown)=>void
  const writes:any[]=[]
  const api={bankSpace:{admin:{
    settings:async()=>({...settings}),
    departments:async()=>[],
    saveSettings:async(body:any)=>{
      writes.push(body)
      if(writes.length===1)return new Promise((_resolve,reject)=>{rejectWrite=reject})
      return {...body}
    },
  }}}
  const {vm}=fixture(t).component(registration,{...i18n,...tdesign,'@/api/bankSpace':api});await flush()
  assert.match(registrationSource,/v-model="draft\.approver_rule"[^>]*:disabled="saving"/)
  assert.match(registrationSource,/v-model="draft\.escalate_after_days"[^>]*:disabled="saving \|\| draft\.approver_rule === 'system_admin_only'"/)
  assert.match(registrationSource,/v-model="draft\.plaza_max_level"[^>]*:disabled="saving"/)
  assert.match(registrationSource,/v-model="draft\.department_default_level"[^>]*:disabled="saving"/)
  assert.match(registrationSource,/v-if="original && dirty" class="bank-savebar"/)
  vm.draft.department_default_level='download'
  const pending=vm.save()
  assert.equal(vm.saving,true)
  assert.equal(vm.dirty,true)
  await vm.save()
  assert.equal(writes.length,1)
  rejectWrite({status:500})
  await pending
  await flush()
  assert.equal(vm.saving,false)
  assert.equal(vm.dirty,true)
  assert.equal(vm.draft.department_default_level,'download')
  vm.draft.approver_rule='system_admin_only'
  await vm.save()
  assert.equal(writes.length,2)
  assert.equal(writes[1].department_default_level,'download')
  assert.equal(writes[1].approver_rule,'system_admin_only')
  assert.equal(vm.dirty,false)
  assert.equal(vm.original.approver_rule,'system_admin_only')
})

test('registration admin summary handles empty enabled departments without changing configured copy',async t=>{
  const api={bankSpace:{admin:{settings:async()=>({...settings}),departments:async()=>[]}}}
  const {vm}=fixture(t).component(registration,{...i18n,...tdesign,'@/api/bankSpace':api});await flush()
  assert.equal(vm.departmentAdminSummary,'尚无在用部门')
  assert.equal(vm.departmentAdminAction,'前往bankAdmin.settings.navDepartments')
  vm.departments=[{id:'off',name:'停用部门',enabled:false,member_count:1,admins:[]}]
  assert.equal(vm.departmentAdminSummary,'尚无在用部门')
  assert.equal(vm.departmentAdminAction,'前往bankAdmin.settings.navDepartments')
  vm.departments=[{id:'missing',name:'零售金融部',enabled:true,member_count:3,admins:[]}]
  assert.equal(vm.departmentAdminSummary,'bankAdmin.settings.registration.adminsMissing')
  assert.equal(vm.departmentAdminAction,'bankAdmin.settings.departments.setAdmins')
  vm.departments=[{id:'set',name:'信息科技部',enabled:true,member_count:3,admins:[{}]}]
  assert.equal(vm.departmentAdminSummary,'bankAdmin.settings.registration.adminsAllSet')
  assert.equal(vm.departmentAdminAction,'bankAdmin.settings.departments.setAdmins')
})

test('department add is acknowledged only after the write and trims the name',async t=>{
  const names:string[]=[]
  const api={bankSpace:{directoryUsers:async()=>[],admin:{departments:async()=>names.map((name,i)=>({id:'d'+i,name,enabled:true,member_count:0,admins:[]})),
    addDepartment:async(n:string)=>{names.push(n);return {id:'d'+(names.length-1),name:n,enabled:true,member_count:0,admins:[]}}}}}
  const {vm}=fixture(t).component(departments,{...i18n,...tdesign,'@/api/bankSpace':api});await flush()
  vm.openName('add');vm.nameValue='   ';await vm.saveName();assert.equal(names.length,0);assert.ok(vm.nameError)
  vm.nameValue='  信贷管理部  ';await vm.saveName()
  assert.deepEqual(names,['信贷管理部']);assert.equal(vm.rows[0].name,'信贷管理部');assert.equal(vm.nameDialog,null)
})

test('dirty registration settings block navigation until discard is confirmed', async t => {
  let dialog: any
  const api = { bankSpace: { admin: { settings: async () => ({ ...settings }), departments: async () => [] } } }
  const { vm } = fixture(t).component(registration, {
    ...i18n, '@/api/bankSpace': api,
    'tdesign-vue-next': { DialogPlugin: { confirm: (options: any) => {
      dialog = options
      return { destroy() {} }
    } } },
  })
  await flush()
  assert.equal(vm.confirmLeave(), true)
  vm.draft.escalate_after_days = 7
  const pending = vm.confirmLeave()
  assert.equal(vm.confirmLeave(), pending)
  dialog.onClose()
  assert.equal(await pending, false)
  assert.equal(vm.draft.escalate_after_days, 7)
  const discard = vm.confirmLeave()
  dialog.onConfirm()
  assert.equal(await discard, true)
})

test('share approval can only lower the level; rejection requires a comment',async t=>{
  const share={id:'r1',kind:'department_share',status:'pending',kb:{id:'kb',name:'季度经营分析',document_count:42,owner_name:'张敏'},
    applicant:{user_id:'u1',name:'张敏',department_name:'零售金融部'},target:{department_id:'d',department_name:'零售金融部',member_count:236},
    level:'read',watermark:false,reshare:false,approver:{kind:'department_admin',names:['王芳']},escalated:false,created_at:'2026-12-11T06:02:00Z',timeline:[]}
  const calls:any[]=[]
  const api={GRANT_LEVELS:['search_only','read','download','edit'],atLeast:(a:string,b:string)=>['search_only','read','download','edit','manage'].indexOf(a)>=['search_only','read','download','edit','manage'].indexOf(b),
    bankSpace:{approval:async()=>({...share}),approve:async(...a:any[])=>{calls.push(['approve',...a]);return {...share,status:'approved'}},reject:async(...a:any[])=>{calls.push(['reject',...a]);return {...share,status:'rejected'}},withdrawRequest:async()=>share}}
  const {vm}=fixture(t).component(detail,{...i18n,...tdesign,'@/api/bankSpace':api},{kind:'department_share',id:'r1',canDecide:true,meId:'admin'});await flush()
  assert.deepEqual(vm.levelOptions.map((o:any)=>o.value),['search_only','read'])
  assert.equal(vm.withdrawable,false)
  vm.reject();await flush();assert.equal(calls.length,0);assert.ok(vm.commentError)
  vm.level='search_only';vm.watermark=true;vm.approve();await flush()
  assert.equal(calls[0][0],'approve');assert.deepEqual({...calls[0][3]},{comment:undefined,level:'search_only',watermark:true,allow_download:false})
  assert.equal(vm.detail.status,'approved');assert.equal(vm.decidable,false)
})
