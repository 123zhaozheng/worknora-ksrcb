<script setup lang="ts">
import {ref,shallowRef} from 'vue'
import { getMatchedControlledScope,type ControlledWorkspace } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import {getDeptLibraries,saveDeptLibrary,type DeptLibrary} from '@/api/bankDirectory'
import {useBankScope,useFormFocus} from './useBankScope'
import BankLibraryMembers from './BankLibraryMembers.vue'
const editing=shallowRef<{library?:DeptLibrary}|null>(null),members=ref(''),name=ref('')
const {heading,open,restore}=useFormFocus()
const auth=useAuthStore()
async function desk(s:AbortSignal) {
 const tenant=auth.effectiveTenantId
 if(!tenant)throw Error('未选择机构')
 const [libraries,scope]=await Promise.all([getDeptLibraries(s),getMatchedControlledScope(tenant,s)])
 const grants=new Map<string,ControlledWorkspace>(scope.workspaces.map(w=>[w.kb_id,w]))
 return {...libraries,organization:scope.identity.organization,grants}
}
const {data,loading,saving,receipt,problem,change,reload}=useBankScope(desk,()=>{editing.value=null;members.value='';name.value=''})
function start(e:Event,lib?:DeptLibrary){if(!data.value||(lib?!lib.can_manage:!data.value.can_create))return;editing.value={library:lib};name.value=lib?.name||'';members.value='';open(e)}
function cancel(){editing.value=null;restore()}
async function save(){const d=data.value,e=editing.value;if(!e||!d||!name.value.trim())return;const n=name.value.trim(),id=e.library?.id||'';await change(s=>saveDeptLibrary(n,d.revision,id,s),id?'库名称已更新。':'部门知识库已创建。投稿和查阅权限需单独分配。');if(!editing.value)restore()}
</script>
<template><main class="bank-panel bank-page"><div class="bank-inner">
 <header class="bank-stack"><div><router-link class="bank-link" :to="{name:'knowledgeBaseList'}"><t-icon name="chevron-left"/>知识库</router-link></div><div class="bank-head"><h1 tabindex="-1">部门知识库</h1><button class="bank-btn" :disabled="loading||saving" @click="reload()"><t-icon name="refresh"/>刷新</button></div></header>
 <p v-if="loading" role="status">正在读取本部门知识库…</p><p v-if="receipt" class="bank-notice" role="status">{{receipt}}</p><p v-if="problem" class="bank-notice bank-alert" role="alert">{{problem}}</p>
 <section class="bank-card" v-if="data"><div class="bank-head"><div><h2>{{[data.organization?.name,data.department?.name].filter(Boolean).join(' / ')||'本部门'}}</h2><p class="bank-meta">部门库归属固定，文档送审后才会发布。</p></div><button v-if="data.can_create&&!editing" class="bank-btn bank-primary" data-bank-focus="library-new" @click="start($event)"><t-icon name="folder-add"/>新建部门库</button></div>
 <form class="bank-form" v-if="editing" @submit.prevent="save" @keydown.esc.stop.prevent="!saving&&cancel()"><h3 tabindex="-1" ref="heading">{{editing.library?'修改库名称':'新建部门知识库'}}</h3><label>知识库名称<input class="bank-input" v-model="name" required maxlength="80" placeholder="例如：运营制度库" :disabled="saving"></label><p>归属部门：{{[data.organization?.name,data.department?.name].filter(Boolean).join(' / ')||'所属部门'}}</p><div class="bank-actions"><button class="bank-btn bank-primary" :disabled="saving||!name.trim()">{{editing.library?'保存名称':'创建知识库'}}</button><button type="button" class="bank-btn" :disabled="saving" @click="cancel">取消</button></div></form>
 <p v-else-if="!data.libraries.length">{{data.can_create?'目前还没有可管理的库。可以先创建本部门第一个知识库。':'暂无可管理的知识库。请从知识库首页打开已获授权的资料。'}}</p>
 <article class="bank-row bank-stack" v-for="lib in data.libraries" :key="lib.id"><div class="bank-head"><div><h3>{{lib.name}}</h3><p class="bank-meta">{{[lib.organization?.name,lib.department?.name].filter(Boolean).join(' / ')||'归属待确认'}} · {{lib.can_manage?'部门管理范围':'部门归属'}}</p></div><div v-if="lib.can_manage&&!editing" class="bank-actions">
 <button type="button" class="bank-btn" :data-bank-focus="'library-name-'+lib.id" @click="start($event,lib)">修改库名称</button><button type="button" class="bank-btn" :aria-expanded="members===lib.id" @click="members=members===lib.id?'':lib.id"><t-icon name="usergroup"/>库内授权</button></div></div>
 <div class="bank-actions" v-if="data.grants.has(lib.id)">
  <router-link v-if="data.grants.get(lib.id)?.can_read" class="bank-link" :to="{name:'controlledKnowledgeWorkspace',params:{kbId:lib.id}}"><t-icon name="book-open"/>查看授权资料</router-link>
  <router-link v-if="data.grants.get(lib.id)?.can_author||data.grants.get(lib.id)?.can_review" class="bank-link" :to="{name:'controlledKnowledgeWorkspace',params:{kbId:lib.id},query:{panel:'publication'}}"><t-icon name="file"/>草稿与复核</router-link>
 </div><p v-else class="bank-meta">{{lib.can_manage?'管理本库不代表可以阅读或投稿。可在库内授权中给符合条件的员工分配权限。':'如需投稿或查阅，请联系部门知识库管理员。'}}</p>
 <BankLibraryMembers v-if="lib.can_manage&&members===lib.id" :key="lib.id" :kb="lib.id" />
 </article></section>
 </div></main></template>
<style src="./bank-ui.css"></style>
