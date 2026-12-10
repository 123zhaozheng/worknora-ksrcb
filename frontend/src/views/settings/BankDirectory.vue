<script setup lang="ts">
import {onMounted,onBeforeUnmount,ref,shallowRef} from 'vue'
import {bankDirectory,createDepartment,setDepartmentStatus,decideEnrollment,type BankDepartment,type BankEnrollment} from '@/api/bankDirectory'
import PublishedAccess from '../department/PublishedAccess.vue'
import {controlledHttpStatus} from '@/api/bankControlled'
const departments=shallowRef<BankDepartment[]>([]), requests=shallowRef<BankEnrollment[]>([])
const tab=ref<'departments'|'enrollments'|'libraries'>('departments'), name=ref(''), loading=ref(true), saving=ref(false)
const error=ref(''), notice=ref(''), denied=ref(false)
let call:AbortController|undefined, alive=true
async function load(){
  call?.abort();const r=call=new AbortController();loading.value=true;error.value='';denied.value=false
  departments.value=[];requests.value=[]
  try{
    const data=await bankDirectory(r.signal)
    if(!r.signal.aborted){departments.value=data.departments;requests.value=data.enrollments}
  }catch(e){if(!r.signal.aborted){denied.value=controlledHttpStatus(e)===403;error.value=denied.value?'无部门管理权限。':'未能加载，请重试。'}}
  finally{if(!r.signal.aborted)loading.value=false}
}
async function act(run:()=>Promise<void>,message:string){
  if(saving.value||loading.value||denied.value)return
  saving.value=true;error.value='';notice.value=''
  try{await run();if(alive){notice.value=message;await load()}}
  catch(e){if(alive){denied.value=controlledHttpStatus(e)===403;error.value=denied.value?'无部门管理权限。':'操作未确认，请刷新后核对。'}}
  finally{if(alive)saving.value=false}
}
function add(){const n=name.value.trim();if(n)void act(async()=>{await createDepartment(n);name.value=''},'部门已新增。')}
onMounted(load);onBeforeUnmount(()=>{alive=false;call?.abort()})
</script>
<template>
<section aria-labelledby="bd-title" class="directory">
  <h2 id="bd-title">部门与员工</h2>
  <div class="tabs" aria-label="部门管理">
    <button type="button" :aria-pressed="tab==='departments'" @click="tab='departments'">部门名录</button>
    <button type="button" :aria-pressed="tab==='enrollments'" @click="tab='enrollments'">注册审核 <small>{{requests.length}}</small></button>
    <button type="button" :aria-pressed="tab==='libraries'" @click="tab='libraries'">部门知识库</button>
  </div>
  <p v-if="notice" role="status">{{notice}}</p>
  <p v-if="error" role="alert">{{error}} <button type="button" @click="load">刷新</button></p>
  <p v-if="loading" role="status">正在加载…</p>
  <template v-else-if="!denied">
    <template v-if="tab==='departments'">
      <form class="create" @submit.prevent="add"><label>部门名称 <input v-model="name" required maxlength="80" autocomplete="off" /></label><button type="submit" :disabled="saving||!name.trim()">新增部门</button></form>
      <ul><li v-for="d in departments" :key="d.id"><strong>{{d.name}}</strong><small>{{d.enabled?'启用中':'已停用'}}</small>
        <t-popconfirm :content="d.enabled?'停用此部门？新员工将无法选择该部门。':'重新启用此部门？'" @confirm="act(()=>setDepartmentStatus(d.id,!d.enabled),'部门状态已更新。')">
          <button type="button" :disabled="saving">{{d.enabled?'停用':'启用'}}</button>
        </t-popconfirm></li></ul>
      <p v-if="!departments.length && !error">还没有部门。先添加一个，员工注册时就能选择。</p>
    </template>
    <PublishedAccess v-else-if="tab==='libraries'" />
    <template v-else>
      <p>审核通过只确认部门归属，不授予知识库查阅或管理权限。</p>
      <ul><li v-for="r in requests" :key="r.id"><span><strong>{{r.username}}</strong><small>{{r.email}}</small></span><span>{{r.department_name}}</span>
        <t-popconfirm :content="'确认 '+r.username+' 属于'+r.department_name+'？'" @confirm="act(()=>decideEnrollment(r.id,'approve'),'员工注册已通过。')"><button type="button" :disabled="saving">通过</button></t-popconfirm>
        <t-popconfirm :content="'拒绝 '+r.username+' 的注册申请？'" @confirm="act(()=>decideEnrollment(r.id,'reject'),'注册申请已拒绝。')"><button type="button" :disabled="saving">拒绝</button></t-popconfirm>
      </li></ul><p v-if="!requests.length && !error">没有待审核的员工。</p>
    </template>
  </template>
</section>
</template>
<style scoped>
.directory{color:var(--td-text-color-primary)}h2{margin:0 0 var(--app-space-6);font-size:22px}.tabs,.create,li{display:flex;flex-wrap:wrap;align-items:center;gap:var(--app-space-3)}.tabs{margin-bottom:var(--app-space-5)}.tabs button[aria-pressed=true]{background:#e7f2ec;color:#22523e}button,input{font:inherit;border:1px solid var(--td-component-stroke);background:var(--td-bg-color-container);color:inherit;border-radius:5px;padding:var(--app-space-2) var(--app-space-3)}button{cursor:pointer}button:disabled{cursor:default;opacity:.5}.create{margin-bottom:var(--app-space-4)}ul{list-style:none;padding:0}li{border-bottom:1px solid var(--td-component-stroke);padding:var(--app-space-3) 0}li>:first-child{flex:1;overflow-wrap:anywhere}.directory small,.directory p{color:var(--td-text-color-secondary)}li small{display:block}small{font-size:var(--app-text-sm)}
</style>
