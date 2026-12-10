import assert from 'node:assert/strict'
import test from 'node:test'
import {fixture,flush} from '../../../test-utils/vueFixture.ts'

const api=(reviewers:()=>Promise<any[]>)=>({
  controlledHttpStatus:()=>0,
  getControlledQueue:async()=>({can_author:true,can_upload_text:false,rows:[]}),
  getControlledReviewers:reviewers,
  createControlledDraft:async()=>{},uploadControlledDraft:async()=>{},performPublicationAction:async()=>{},
})
const mount=(t:any,reviewers:()=>Promise<any[]>)=>fixture(t).component(new URL('./ControlledPublication.vue',import.meta.url),{
  '@/api/bankControlled':api(reviewers),
  '@/composables/useCompactViewport':{restoreDialogFocus:()=>{}},
  'tdesign-vue-next':{},
  './labels':{useControlledLabels:()=>({value:new Proxy({},{get:(_,k)=>String(k)})})},
},{kbId:'kb-1'})

test('the reviewer is chosen from the colleagues who may review, never typed as an ID',async t=>{
  const {vm}=mount(t,async()=>[{user_id:'u-2',name:'王佳',employee_id:'E10003'}])
  await flush()
  assert.deepEqual(Array.from(vm.reviewerOptions,(o:any)=>o.label),['王佳 · E10003'])
  assert.equal(vm.reviewer,'u-2','a single eligible reviewer is preselected')
})

test('an empty list leaves no reviewer selected',async t=>{
  const {vm}=mount(t,async()=>[])
  await flush()
  assert.equal(vm.reviewerOptions.length,0)
  assert.equal(vm.reviewer,'')
  assert.equal(vm.reviewersFailed,false)
})

test('a failed list is reported instead of leaving a silent empty picker',async t=>{
  const {vm}=mount(t,async()=>{throw new Error('offline')})
  await flush()
  assert.equal(vm.reviewersFailed,true)
})
