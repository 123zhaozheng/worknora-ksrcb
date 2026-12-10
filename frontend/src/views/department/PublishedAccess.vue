<script setup lang="ts">
import {computed,ref,shallowRef,watch,onBeforeUnmount} from 'vue'
import * as bank from '@/api/enrolledLibraries'
import {controlledHttpStatus} from '@/api/bankControlled'
const props=defineProps<{libraryId?:string}>()
const list=shallowRef<bank.ManagedBankCatalogue>(), readers=shallowRef<bank.PublishedAssignments>()
const kb=ref(''), dept=ref(''), name=ref(''), member=ref('')
const chosen=computed(()=>readers.value?.candidates.find(c=>c.user_id===member.value))
const phase=ref<'idle'|'loading'|'saving'>('idle'),error=ref(''),notice=ref('')
let current:AbortController|undefined
function begin(next:'loading'|'saving'){
  current?.abort();const c=current=new AbortController()
  phase.value=next;error.value='';return c
}
function failure(err:unknown,r:AbortController) {
  if(r.signal.aborted)return
  const status=controlledHttpStatus(err)
  if(status===403||status===404||status===401){list.value=undefined;readers.value=undefined;member.value='';error.value='你没有此知识库的授权管理权限。'}
  else{readers.value=undefined;error.value=status===409?'名单已变更，请刷新后重新选择。':'操作未确认，请刷新核对。'}
}
async function load(){
  const r=begin('loading');list.value=undefined;readers.value=undefined;member.value=''
  try{
    const result=await bank.catalog(r.signal)
    if(r.signal.aborted)return
    if(props.libraryId&&!result.libraries.some(x=>x.kb_id===props.libraryId)){error.value='此知识库不支持注册员工授权。';return}
    list.value=result
    if(!result.departments.some(x=>x.id===dept.value))dept.value=result.departments[0]?.id||''
    kb.value=props.libraryId||(result.libraries.some(x=>x.kb_id===kb.value)?kb.value:result.libraries[0]?.kb_id)||''
    if(kb.value)await loadReaders()
  }catch(e){failure(e,r)}finally{if(!r.signal.aborted)phase.value='idle'}
}
async function loadReaders(){
  const r=begin('loading');readers.value=undefined;member.value=''
  try{
    const result=await bank.assignments(kb.value,r.signal)
    if(!r.signal.aborted)readers.value=result
  }catch(e){failure(e,r)}finally{if(!r.signal.aborted)phase.value='idle'}
}
async function create(){
  const n=name.value.trim()
  if(phase.value!=='idle'||!list.value?.departments.some(d=>d.id===dept.value)||!n||props.libraryId)return
  const r=begin('saving');notice.value=''
  try{await bank.create(dept.value,n,r.signal);if(r.signal.aborted)return;name.value='';notice.value='部门知识库已创建。';await load()}
  catch(e){failure(e,r)}
  finally{if(!r.signal.aborted)phase.value='idle'}
}
async function save(){
  const p=chosen.value,rev=readers.value?.revision
  if(phase.value!=='idle'||!p||rev===undefined||!list.value?.libraries.some(l=>l.kb_id===kb.value))return
  const r=begin('saving'), enable=!p.assigned;notice.value=''
  try{await bank.assign(kb.value,p.user_id,enable,rev,r.signal);if(r.signal.aborted)return;notice.value=enable?'已授予该员工已发布资料的查阅权限。':'已撤销该员工的直接查阅权限。';await loadReaders()}
  catch(e){failure(e,r)}
  finally{if(!r.signal.aborted)phase.value='idle'}
}
watch(()=>props.libraryId,()=>{notice.value='';void load()},{immediate:true})
onBeforeUnmount(()=>current?.abort())
</script>
<template>
<section class="published-access" aria-label="已发布资料查阅授权">
  <p v-if="notice" role="status">{{notice}}</p>
  <p v-if="error" role="alert">{{error}} <button type="button" @click="load">刷新</button></p>
  <p v-if="phase==='loading'&&!list" role="status">正在加载知识库…</p>
  <template v-if="list">
    <form v-if="!libraryId&&list.departments.length" class="new-library" @submit.prevent="create">
      <label>所属部门<select v-model="dept" :disabled="phase!=='idle'"><option v-for="d in list.departments" :key="d.id" :value="d.id">{{d.name}}</option></select></label>
      <label>知识库名称<input v-model="name" required maxlength="80" autocomplete="off"/></label>
      <button type="submit" :disabled="phase!=='idle'||!name.trim()">新建部门知识库</button>
    </form>
    <p v-if="!list.libraries.length">暂无可管理的部门知识库。</p>
    <template v-else>
      <label v-if="!libraryId">知识库<select v-model="kb" :disabled="phase!=='idle'" @change="notice='';loadReaders()"><option v-for="l in list.libraries" :key="l.kb_id" :value="l.kb_id">{{l.department_name}} · {{l.name}}</option></select></label>
      <p>仅限本库已发布资料，不包含草稿、原件下载或管理权限。</p>
      <p v-if="readers&&!readers.candidates.length">本部门暂无可授权的已核实员工。</p>
      <div v-else-if="readers" class="assign">
        <label>员工<select v-model="member" :disabled="phase!=='idle'"><option disabled value="">选择员工</option><option v-for="p in readers.candidates" :key="p.user_id" :value="p.user_id">{{p.name}} · {{p.assigned?'已直接授权':'未直接授权'}}</option></select></label>
        <t-popconfirm v-if="chosen" :content="(chosen.assigned?'撤销':'授予')+' '+chosen.name+' 的已发布资料查阅权限？'" @confirm="save"><button type="button" :disabled="phase!=='idle'">{{chosen.assigned?'撤销查阅':'授予查阅'}}</button></t-popconfirm>
      </div>
    </template>
  </template>
</section>
</template>
<style scoped>
.published-access{color:var(--td-text-color-primary);font-size:var(--app-text-base)}.new-library,.assign{display:flex;flex-wrap:wrap;align-items:end;gap:var(--app-space-3)}.new-library{padding:var(--app-space-3) 0 var(--app-space-5);margin-bottom:var(--app-space-4);border-bottom:1px solid var(--td-component-stroke)}label{display:inline-grid;gap:var(--app-space-1)}button,select,input{border:1px solid var(--td-component-stroke);border-radius:5px;padding:var(--app-space-2) var(--app-space-3);color:inherit;background:var(--td-bg-color-container);font:inherit}button{cursor:pointer}p{color:var(--td-text-color-secondary)}
</style>
