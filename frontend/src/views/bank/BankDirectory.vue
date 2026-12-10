<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef } from 'vue'
import { type Candidate, type Person, type Unit, archiveUnit, getCandidates, getDirectory, issue, saveMember, saveUnit } from '@/api/bankDirectory'
import { useAuthStore } from '@/stores/auth'
import BankMoreActions from './BankMoreActions.vue'
import {nextAssignment,directoryDepartmentName,directoryDuties,hasDirectoryDepartment} from './permissions'
import { useBankScope, useFormFocus } from './useBankScope'

type Kind='organizations'|'departments'
type Edit={mode:'unit'|'archive';kind:Kind;unit?:Unit}|{mode:'person';person:Candidate;previous?:Person}
const editing=shallowRef<Edit|null>(null),name=ref(''),org=ref(''),dept=ref(''),manager=ref(false),create=ref(false),active=ref(true)
const q=ref(''),results=shallowRef<Candidate[]>([]),searched=ref(false),searching=ref(false),searchError=ref('')
let finder:AbortController|undefined
const {heading,open,restore}=useFormFocus()
const auth=useAuthStore()
function clearSearch(){finder?.abort();searching.value=false;searched.value=false;searchError.value='';results.value=[]}
function reset(){editing.value=null;name.value='';org.value='';dept.value='';q.value='';clearSearch()}
const {data,loading,saving,receipt,problem,reload,change}=useBankScope(getDirectory,reset)
const units=computed(()=>data.value?.departments??[]),orgs=computed(()=>data.value?.organizations??[])
const members=computed(()=>data.value?.members??[])
const assignedPeople=computed(()=>members.value.filter(person=>hasDirectoryDepartment(person,units.value)))
// A successful directory read establishes the caller's role. Protection on a
// different account does not mean that account is an organization administrator.
const adminWithoutDepartment=computed(()=>Boolean(data.value&&auth.currentUserId&&!assignedPeople.value.some(m=>m.user_id===auth.currentUserId)))
const orgName=(id?:string)=>orgs.value.find(x=>x.id===id)?.name||'尚未归属机构'
function pathOf(id?:string){const d=units.value.find(x=>x.id===id);return d?orgName(d.organization_id)+' / '+directoryDepartmentName(d):'尚未分配'}
const orphan=computed(()=>units.value.filter(d=>!orgs.value.some(o=>o.id===d.organization_id)))
function unitEditor(kind:Kind,e:Event,unit?:Unit,parent='',remove=false){receipt.value='';editing.value={kind,unit,mode:remove?'archive':'unit'};name.value=unit?.name||'';org.value=unit?.organization_id||parent||orgs.value[0]?.id||'';open(e)}
function editMember(p:Candidate,e:Event,previous?:Person){if(previous?.protected)return;receipt.value='';editing.value={mode:'person',person:p,previous};dept.value=previous?.department_id||'';manager.value=previous?.department_manager===true;create.value=previous?.can_create_library===true;active.value=previous?.active??true;open(e)}
const moving=computed(()=>editing.value?.mode==='person'&&Boolean(editing.value.previous?.department_id)&&editing.value.previous?.department_id!==dept.value)
function deptChanged(){if(moving.value){manager.value=false;create.value=false}}
function toggleActive(){if(!active.value){manager.value=false;create.value=false}}
const reactivating=computed(()=>editing.value?.mode==='person'&&editing.value.previous?.active===false&&active.value)
const viewer=computed(()=>editing.value?.mode==='person'&&editing.value.person.native_role==='viewer')
function cancel(){if(saving.value)return;editing.value=null;restore()}
async function submit(){
 const d=data.value,e=editing.value;if(!d||!e)return
 if(e.mode==='archive'&&e.unit) await change(s=>archiveUnit(e.kind,e.unit!.id,d.revision,s),'已归档。')
 else if(e.mode==='unit'){
   if(!name.value.trim()||(e.kind==='departments'&&!org.value))return
   const body={revision:d.revision,name:name.value.trim(),...(e.kind==='departments'&&(!e.unit||!e.unit.organization_id)?{organization_id:org.value}:{})}
   await change(s=>saveUnit(e.kind,body,e.unit?.id,s),e.unit?'名称已更新。':'已创建。')
 }else if(e.mode==='person'){
   if(!dept.value)return
   const assignment=nextAssignment(e.previous,dept.value,active.value,manager.value,create.value,e.person.native_role)
   await change(s=>saveMember(e.person.user_id,{revision:d.revision,...assignment},s),'人员信息已更新。')
 }
 if(!editing.value)restore()
}
async function search(){
 clearSearch();const term=q.value.trim();if(!term||!data.value)return
 const call=finder=new AbortController();searching.value=true
 try{const rows=await getCandidates(term,call.signal);if(!call.signal.aborted){searched.value=true;results.value=rows}}
 catch(err){if(!call.signal.aborted){searchError.value=issue(err).message;if([403,404].includes(issue(err).status))await reload()}}
 finally{if(!call.signal.aborted)searching.value=false}
}
function known(p:Candidate){return members.value.find(m=>m.user_id===p.user_id)}
onBeforeUnmount(()=>finder?.abort())
</script>
<template>
 <main class="bank-panel bank-page"><div class="bank-inner">
 <header class="bank-stack"><div><router-link class="bank-link" :to="{name:'knowledgeBaseList'}"><t-icon name="chevron-left"/>知识库</router-link></div>
 <div class="bank-head"><h1 tabindex="-1">组织与人员</h1><button class="bank-btn" :disabled="loading||saving" @click="reload()"><t-icon name="refresh"/>刷新</button></div></header>
 <p role="status" v-if="loading">正在读取组织信息…</p><p v-if="problem" class="bank-notice bank-alert" role="alert">{{problem}}</p><p v-if="receipt" class="bank-notice" role="status">{{receipt}}</p>
 <template v-if="data">
 <section v-if="editing" class="bank-card">
  <form class="bank-form" @submit.prevent="submit" @keydown.esc.stop.prevent="cancel">
  <h2 ref="heading" tabindex="-1">{{editing.mode==='person'?(editing.previous?'调整人员职责':'分配人员'):((editing.mode==='archive'?'归档':editing.unit?'修改':'新建')+(editing.kind==='organizations'?'机构':'部门'))}}</h2>
  <template v-if="editing.mode==='person'">
   <p><strong>{{editing.person.name}}</strong><span v-if="editing.previous"> · 当前 {{pathOf(editing.previous.department_id)}}</span></p>
   <label>所属部门<select aria-label="所属部门" v-model="dept" class="bank-input" required :disabled="saving" @change="deptChanged"><option value="" disabled>选择部门</option><option v-for="d in units" :key="d.id" :value="d.id">{{orgName(d.organization_id)}} / {{directoryDepartmentName(d)}}</option></select></label>
   <label class="bank-check"><input type="checkbox" v-model="active" @change="toggleActive" :disabled="saving">启用任职</label>
   <p v-if="moving" class="bank-notice">调岗后原部门职责不会保留。请先保存新部门，再另行授予职责。</p>
   <p v-else-if="!active" class="bank-notice">停用后将失去该任职带来的权限。账号本身不会被删除。</p>
   <p v-else-if="reactivating" class="bank-notice">恢复任职不会恢复旧授权。保存后需要重新分配职责。</p>
   <template v-if="active&&!moving&&!reactivating">
    <label class="bank-check"><input type="checkbox" v-model="manager" :disabled="saving||viewer">部门知识库管理员</label>
    <p v-if="manager" class="bank-meta">管理员可创建和管理本部门知识库，不会自动获得正文或复核权。</p>
    <label v-else class="bank-check"><input type="checkbox" v-model="create" :disabled="saving||viewer">允许创建部门知识库</label>
    <small v-if="viewer">此账号是空间查看者，不能授予建库或管理职责。</small>
   </template>
  </template>
  <template v-else-if="editing.mode==='archive'"><p>确认归档「{{editing.unit?.name}}」？仍有人员、库或授权关联时不能归档。</p></template>
  <template v-else>
   <p v-if="editing.kind==='departments'&&editing.unit&&!editing.unit.name" class="bank-notice">{{directoryDepartmentName(editing.unit)}}。请核对原部门，再填写名称和所属机构。</p>
   <label v-if="editing.kind==='departments'">所属机构<select aria-label="所属机构" v-model="org" class="bank-input" :disabled="saving||Boolean(editing.unit?.organization_id)" required><option v-for="o in orgs" :key="o.id" :value="o.id">{{o.name}}</option></select></label>
   <label>{{editing.kind==='organizations'?'机构名称':'部门名称'}}<input v-model="name" class="bank-input" required maxlength="80" :disabled="saving" autocomplete="off"></label>
  </template>
  <div class="bank-actions"><button class="bank-btn bank-primary" type="submit" :disabled="saving||loading">{{saving?'保存中…':editing.mode==='archive'?'确认归档':editing.mode==='person'&&!active?'确认停用任职':'保存'}}</button><button class="bank-btn" type="button" :disabled="saving" @click="cancel">取消</button></div>
  </form>
 </section>
 <section class="bank-card" v-if="!editing"><div class="bank-head"><h2><t-icon name="root-list"/> 机构与部门</h2><button class="bank-btn" :class="{'bank-primary':!orgs.length}" data-bank-focus="organization-new" @click="unitEditor('organizations',$event)"><t-icon name="add"/>新建机构</button></div>
 <p v-if="!orgs.length">还没有机构。先建立总行或分行，再添加其下属部门。</p>
 <article v-for="o in orgs" :key="o.id" class="bank-row bank-stack">
  <div class="bank-head"><h3>{{o.name}}</h3><div class="bank-actions"><button class="bank-btn" :data-bank-focus="'department-new-'+o.id" @click="unitEditor('departments',$event,undefined,o.id)">新建部门</button><BankMoreActions :label="o.name+'的机构操作'"><button class="bank-btn" @click="unitEditor('organizations',$event,o)">修改机构</button><button class="bank-btn" @click="unitEditor('organizations',$event,o,'',true)">归档机构</button></BankMoreActions></div></div>
  <p v-if="!units.some(d=>d.organization_id===o.id)" class="bank-meta">该机构还没有部门。</p>
  <ul class="bank-unit-list"><li v-for="d in units.filter(x=>x.organization_id===o.id)" :key="d.id" class="bank-head bank-row"><span>{{directoryDepartmentName(d)}}</span><BankMoreActions :label="o.name+' / '+d.name+'的部门操作'"><button class="bank-btn" @click="unitEditor('departments',$event,d)">修改部门</button><button class="bank-btn" @click="unitEditor('departments',$event,d,'',true)">归档部门</button></BankMoreActions></li></ul>
 </article>
 <div v-if="orphan.length" class="bank-stack"><h3>尚未归属机构的部门</h3><div v-for="d in orphan" :key="d.id" class="bank-row bank-head"><span>{{directoryDepartmentName(d)}}</span><button class="bank-btn" :disabled="!orgs.length" @click="unitEditor('departments',$event,d)">关联机构</button></div></div>
 </section>
 <section v-if="!editing" class="bank-card"><h2><t-icon name="usergroup"/> 人员与职责</h2>
 <form v-if="units.length" class="bank-form" @submit.prevent="search"><label>查找已有账号<input v-model="q" class="bank-input" type="search" required maxlength="50" placeholder="输入姓名或账号" @input="clearSearch"></label><div><button class="bank-btn" :disabled="searching||!q.trim()">{{searching?'查找中…':'查找人员'}}</button></div></form>
 <p v-else>建立部门后，即可给员工分配部门和职责。</p>
 <p role="alert" v-if="searchError">{{searchError}}</p><p role="status" v-if="searched&&!results.length">未找到匹配的在用账号。请核对登录名，或请空间管理员从“设置 → 空间成员”邀请员工，待对方接受后再分配部门。</p>
 <ul v-if="results.length" class="bank-unit-list"><li v-for="p in results" :key="p.user_id" class="bank-row bank-head"><span>{{p.name}} · {{pathOf(known(p)?.department_id)}}</span><button class="bank-btn" :disabled="known(p)?.protected" :data-bank-focus="'search-'+p.user_id" @click="editMember(p,$event,known(p))">{{known(p)?'调整职责':'分配部门'}}</button></li></ul>
 <p v-if="adminWithoutDepartment" class="bank-meta">当前账号：组织管理员 · 尚未分配部门</p>
 <h3>已分配人员</h3><p v-if="!assignedPeople.length">还没有已分配人员。</p><ul class="bank-unit-list"><li v-for="m in assignedPeople" :key="m.user_id" class="bank-row bank-head"><div><strong>{{m.name}}</strong><p class="bank-meta">{{pathOf(m.department_id)}} · {{directoryDuties(m,m.user_id===auth.currentUserId)}}</p></div><button class="bank-btn" :disabled="m.protected" :data-bank-focus="'member-'+m.user_id" @click="editMember(m,$event,m)">{{m.protected?'受保护人员':'调整职责'}}</button></li></ul>
 </section>
 </template></div></main>
</template>
<style src="./bank-ui.css"></style>
