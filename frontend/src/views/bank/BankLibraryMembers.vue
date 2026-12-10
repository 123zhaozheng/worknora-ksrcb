<script setup lang="ts">
import {computed,ref,shallowRef} from 'vue'
import {getLibraryMembers,setLibraryRoles,roles,roleNames,type LibraryMember,type LibraryRole} from '@/api/bankDirectory'
import {nextRoles} from './permissions'
import {useBankScope,useFormFocus} from './useBankScope'
const props=defineProps<{kb:string}>()
const editing=shallowRef<LibraryMember|null>(null),selection=ref<LibraryRole[]>([]),query=ref('')
const {heading,open,restore}=useFormFocus()
const {data,receipt,problem,loading,saving,change,reload}=useBankScope(s=>getLibraryMembers(props.kb,s),()=>{editing.value=null;selection.value=[];query.value=''})
const rows=computed(()=>(data.value?.members||[]).filter(m=>!query.value||m.name.includes(query.value.trim())))
function edit(p:LibraryMember,e:Event){if(!p.assignable_roles.length)return;editing.value=p;selection.value=[...p.roles];open(e)}
async function save(){const d=data.value,p=editing.value;if(!d||!p)return;const next=nextRoles(p,selection.value);await change(s=>setLibraryRoles(props.kb,p.user_id,d.revision,next,s),next.length?'库内权限已更新。':'本页可分配的权限已撤销。');if(!editing.value)restore()}
function cancel(){editing.value=null;restore()}
</script>
<template>
 <section class="bank-stack"><div class="bank-head"><h3>库内人员权限</h3><button class="bank-btn" :disabled="saving||loading" @click="reload()">刷新权限</button></div>
 <p v-if="loading" role="status">正在载入…</p><p v-if="receipt" role="status" class="bank-notice">{{receipt}}</p><p v-if="problem" role="alert" class="bank-notice bank-alert">{{problem}}</p>
 <form v-if="editing" class="bank-form" @submit.prevent="save" @keydown.esc.stop.prevent="!saving&&cancel()">
 <h3 ref="heading" tabindex="-1">调整 {{editing.name}} 的库内权限</h3><p class="bank-meta">只对本库生效。不勾选任何可分配权限即撤销相应授权。</p>
 <label class="bank-check" v-for="r in roles" :key="r"><input type="checkbox" v-model="selection" :value="r" :disabled="saving||!editing.assignable_roles.includes(r)">{{roleNames[r]}}</label>
 <p v-if="editing.additional_policy" class="bank-notice">此人还受其他权限规则约束，本页不能修改。请联系权限管理员核实。</p>
 <div class="bank-actions"><button class="bank-btn bank-primary" :disabled="saving">保存权限</button><button type="button" class="bank-btn" :disabled="saving" @click="cancel">取消</button></div>
 </form>
 <template v-else-if="data">
 <label>查找本部门员工<input class="bank-input" v-model="query" type="search" placeholder="按姓名筛选"></label>
 <p v-if="!rows.length">没有匹配的在岗员工。请核对部门或请组织管理员分配人员。</p>
 <ul class="bank-unit-list"><li v-for="m in rows" :key="m.user_id" class="bank-row bank-head"><div><strong>{{m.name}}</strong><p class="bank-meta">{{m.roles.map(r=>roleNames[r]).join('、')||'未在此分配'}}{{m.additional_policy?' · 另有权限规则':''}}</p></div><button type="button" class="bank-btn" :disabled="!m.assignable_roles.length" :data-bank-focus="'library-member-'+kb+'-'+m.user_id" @click="edit(m,$event)">{{m.assignable_roles.length?'调整权限':'不可修改'}}</button></li></ul>
 </template>
 </section>
</template>
