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
    <button type="button" :aria-pressed="tab==='departments'" @click="tab='departments'"><t-icon name="root-list" size="16px" aria-hidden="true" />部门名录</button>
    <button type="button" :aria-pressed="tab==='enrollments'" @click="tab='enrollments'"><t-icon name="user-checked" size="16px" aria-hidden="true" />注册审核<span v-if="requests.length" class="count">{{requests.length}}</span></button>
    <button type="button" :aria-pressed="tab==='libraries'" @click="tab='libraries'"><t-icon name="folder" size="16px" aria-hidden="true" />部门知识库</button>
  </div>
  <p v-if="notice" role="status">{{notice}}</p>
  <p v-if="error" role="alert" class="line"><t-icon name="error-circle" size="16px" aria-hidden="true" />{{error}} <button type="button" @click="load"><t-icon name="refresh" size="16px" aria-hidden="true" />刷新</button></p>
  <p v-if="loading" role="status" class="line"><t-loading size="16px" />正在加载…</p>
  <template v-else-if="!denied">
    <template v-if="tab==='departments'">
      <form class="create" @submit.prevent="add"><input v-model="name" required maxlength="80" autocomplete="off" placeholder="新部门名称" aria-label="部门名称" /><button type="submit" class="primary" :disabled="saving||!name.trim()"><t-icon name="add" size="16px" aria-hidden="true" />新增部门</button></form>
      <ul><li v-for="d in departments" :key="d.id"><span class="glyph" aria-hidden="true"><t-icon name="usergroup" size="18px" /></span><strong>{{d.name}}</strong><span class="state" :class="{off:!d.enabled}"><t-icon :name="d.enabled?'check-circle-filled':'minus-circle'" size="14px" aria-hidden="true" />{{d.enabled?'启用中':'已停用'}}</span>
        <t-popconfirm :content="d.enabled?'停用此部门？新员工将无法选择该部门。':'重新启用此部门？'" @confirm="act(()=>setDepartmentStatus(d.id,!d.enabled),'部门状态已更新。')">
          <button type="button" class="icon" :disabled="saving" :aria-label="(d.enabled?'停用 ':'启用 ')+d.name" :title="d.enabled?'停用':'启用'"><t-icon :name="d.enabled?'poweroff':'play-circle'" size="16px" aria-hidden="true" /></button>
        </t-popconfirm></li></ul>
      <p v-if="!departments.length && !error" class="empty"><t-icon name="usergroup-add" size="28px" aria-hidden="true" />还没有部门。先添加一个，员工注册时就能选择。</p>
    </template>
    <PublishedAccess v-else-if="tab==='libraries'" />
    <template v-else>
      <p class="line note"><t-icon name="info-circle" size="16px" aria-hidden="true" />审核通过只确认部门归属，不授予知识库查阅或管理权限。</p>
      <ul><li v-for="r in requests" :key="r.id"><span class="glyph" aria-hidden="true">{{r.username.slice(0,1)}}</span><span class="who"><strong>{{r.username}}</strong><small>{{r.email}}</small></span><span class="dept"><t-icon name="usergroup" size="14px" aria-hidden="true" />{{r.department_name}}</span>
        <t-popconfirm :content="'确认 '+r.username+' 属于'+r.department_name+'？'" @confirm="act(()=>decideEnrollment(r.id,'approve'),'员工注册已通过。')"><button type="button" class="icon ok" :disabled="saving" :aria-label="'通过 '+r.username" title="通过"><t-icon name="check" size="16px" aria-hidden="true" /></button></t-popconfirm>
        <t-popconfirm :content="'拒绝 '+r.username+' 的注册申请？'" @confirm="act(()=>decideEnrollment(r.id,'reject'),'注册申请已拒绝。')"><button type="button" class="icon no" :disabled="saving" :aria-label="'拒绝 '+r.username" title="拒绝"><t-icon name="close" size="16px" aria-hidden="true" /></button></t-popconfirm>
      </li></ul><p v-if="!requests.length && !error" class="empty"><t-icon name="user-checked" size="28px" aria-hidden="true" />没有待审核的员工。</p>
    </template>
  </template>
</section>
</template>
<style scoped>
.directory{color:var(--app-ink)}
h2{margin:0 0 var(--app-space-5);font-size:var(--app-page-title);font-weight:600;line-height:1.3}
.tabs,.create,li,.line{display:flex;align-items:center;gap:var(--app-space-3)}
.tabs{gap:var(--app-space-2);margin-bottom:var(--app-space-5);flex-wrap:wrap}
button,input{font:inherit;box-sizing:border-box;min-height:var(--app-control-h);border:1px solid var(--app-line);background:var(--app-surface);color:inherit;border-radius:var(--app-radius-md);padding:0 var(--app-space-3)}
button{display:inline-flex;align-items:center;justify-content:center;gap:var(--app-space-2);cursor:pointer}
button:hover:not(:disabled){background:var(--app-hover)}
button:focus-visible,input:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:1px}
.tabs{padding:2px;gap:2px;border-radius:var(--app-radius-md);background:var(--app-sidebar);width:fit-content}
.tabs button{min-height:32px;border-color:transparent;background:transparent;color:var(--app-ink-2)}
button:disabled{cursor:default;opacity:.5}
.tabs button[aria-pressed=true]{background:var(--app-surface);border-color:transparent;color:var(--app-ink);font-weight:600;box-shadow:0 1px 2px color-mix(in srgb,var(--app-ink) 10%,transparent)}
.count{display:inline-grid;place-items:center;min-width:18px;height:18px;padding:0 var(--app-space-1);border-radius:var(--app-radius-pill);background:var(--td-error-color);color:var(--td-text-color-anti);font-size:var(--app-text-xs);font-weight:600}
.primary{background:var(--td-brand-color);border-color:transparent;color:var(--td-text-color-anti)}
.primary:hover:not(:disabled){background:var(--td-brand-color-hover)}
.create{margin-bottom:var(--app-space-4)}.create input{width:min(280px,100%)}
.icon{width:var(--app-control-h);padding:0}.icon.ok{color:var(--td-success-color)}.icon.no{color:var(--td-error-color)}
ul{list-style:none;padding:0;margin:0;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-surface)}
li{flex-wrap:wrap;min-height:var(--app-setting-row-h);border-bottom:1px solid var(--app-line);padding:var(--app-space-2) var(--app-space-4)}
li:last-child{border-bottom:0}
li>strong,.who{flex:1;min-width:0;overflow-wrap:anywhere}
.glyph{display:grid;place-items:center;flex:none;width:28px;height:28px;border-radius:var(--app-radius-md);background:var(--app-sidebar);color:var(--app-ink-2);font-weight:600}
.state,.dept{display:inline-flex;align-items:center;gap:var(--app-space-1);font-size:var(--app-text-sm);color:var(--td-success-color)}
.state.off{color:var(--td-text-color-placeholder)}.dept{color:var(--td-text-color-secondary)}
.directory small,.directory p{color:var(--app-ink-2)}li small{display:block;font-size:var(--app-text-sm)}
.note{margin:0 0 var(--app-space-3)}
.empty{display:grid;justify-items:center;gap:var(--app-space-3);padding:var(--app-space-10) var(--app-space-4);text-align:center}
</style>
