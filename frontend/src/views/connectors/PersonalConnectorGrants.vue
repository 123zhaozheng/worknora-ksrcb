<script setup lang="ts">
import {computed,ref,watch,onBeforeUnmount} from 'vue'
import {useAuthStore} from '@/stores/auth'
import {listKnowledgeBases} from '@/api/knowledge-base'
import {readTools,writeTools,publishedTools,eligiblePublishedLibraries,type ScopeKind,listPersonalGrants,createPersonalGrant,revokePersonalGrant,type PersonalGrant,type PersonalTool} from '@/api/personalConnector'
const auth=useAuthStore(),libraries=ref<{id:string;name:string}[]>([]),grants=ref<PersonalGrant[]>([])
const eligible=ref<{kb_id:string;title:string}[]>([]),scope=ref<ScopeKind>('personal')
const candidates=computed(()=>scope.value==='published'?eligible.value.map(x=>({id:x.kb_id,name:x.title})):libraries.value)
const dialog=ref<'none'|'new'|'issued'|'revoke'>('none'),app=ref(''),library=ref(''),selected=ref<PersonalTool[]>([])
const shown=ref(false),token=ref(''),url=ref(''),copied=ref(''),error=ref(''),problem=ref(''),working=ref(false),loading=ref(false)
const revoke=ref<PersonalGrant|null>(null)
const usable=computed(()=>auth.hasRole('viewer')&&!!auth.currentUserId&&!!auth.effectiveTenantId)
const canSave=computed(()=>usable.value&&app.value.trim().length>0&&Array.from(app.value.trim()).length<=40&&candidates.value.some(k=>k.id===library.value)&&selected.value.length>0&&!working.value)
const toolGroups=computed(()=>scope.value==='published'?[{name:'已发布资料（只读）',tools:publishedTools}]:[{name:'查阅',tools:readTools},{name:'草稿维护（选填）',tools:writeTools}])
function setScope(value:ScopeKind){scope.value=value;selected.value=[];library.value=candidates.value[0]?.id||''}
let epoch=0,listRequest=0
function forget(){dialog.value='none';token.value='';url.value='';shown.value=false;copied.value='';app.value='';library.value='';selected.value=[];revoke.value=null;problem.value=''}
async function refresh(){
 const request=++listRequest,gen=epoch,user=auth.currentUserId,tenant=Number(auth.effectiveTenantId)
 loading.value=true;error.value='';libraries.value=[];eligible.value=[];grants.value=[]
 if(!usable.value){loading.value=false;return}
 const [g,k,allowed]=await Promise.allSettled([listPersonalGrants(),auth.hasRole('contributor')?listKnowledgeBases({creator:'mine'}):Promise.resolve({success:true,data:[]}),eligiblePublishedLibraries()])
 if(gen!==epoch||request!==listRequest)return
 if(g.status==='fulfilled')grants.value=g.value;else error.value='未能读取连接授权。'
 if(k.status==='fulfilled'&&k.value.success&&Array.isArray(k.value.data))libraries.value=k.value.data.filter((v:any)=>v.id&&v.name&&!v.is_temporary&&v.type==='document'&&v.creator_id===user&&Number(v.tenant_id)===tenant).map((v:any)=>({id:v.id,name:v.name}))
 else error.value+=(error.value?' ':'')+'未能读取个人文档库。'
 if(allowed.status==='fulfilled')eligible.value=allowed.value;else error.value+=(error.value?' ':'')+'未能读取获准转授的发布资料。'
 loading.value=false
}
function open(){forget();setScope(libraries.value.length?'personal':'published');dialog.value='new'}
async function issue(){
 if(!canSave.value)return
 const gen=epoch;working.value=true;problem.value=''
 try{const r=await createPersonalGrant(library.value,app.value.trim(),[...selected.value],scope.value);if(gen!==epoch)return
   url.value=new URL(r.path,window.location.origin).href;token.value=r.token;dialog.value='issued';grants.value=[r.grant,...grants.value.filter(x=>x.id!==r.grant.id)]
 }catch{if(gen===epoch)problem.value='创建未确认，请先刷新授权列表，再决定是否重试。'}finally{if(gen===epoch)working.value=false}
}
function askRevoke(grant:PersonalGrant){forget();revoke.value=grant;dialog.value='revoke'}
async function confirmRevoke(){
 const target=revoke.value;if(!target||working.value)return
 const gen=epoch;working.value=true;problem.value=''
 try{await revokePersonalGrant(target.id);if(gen!==epoch)return;forget();await refresh()}
 catch{if(gen===epoch)problem.value='撤销未确认，请刷新列表核对。'}finally{if(gen===epoch)working.value=false}
}
async function copy(value:string,caption:string){
 const gen=epoch;try{await navigator.clipboard.writeText(value);if(gen===epoch)copied.value=caption+'已复制。'}
 catch{if(gen===epoch)copied.value='无法复制，请手动选中并复制。'}
}
watch([()=>auth.currentUserId,()=>auth.effectiveTenantId,usable],()=>{++epoch;working.value=false;forget();void refresh()},{immediate:true,flush:'sync'})
onBeforeUnmount(()=>{++epoch;++listRequest;forget()})
</script>
<template><section v-if="usable" data-testid="connector-grants" class="personal-connectors" aria-labelledby="my-grants">
<header><h2 id="my-grants">我的应用授权</h2><button data-testid="grant-new" type="button" :disabled="loading||(!libraries.length&&!eligible.length)" @click="open"><t-icon name="add" size="16px" aria-hidden="true"/>新建授权</button></header>
<p v-if="loading" role="status" class="pc-status"><t-loading size="16px"/>正在读取授权…</p><p v-if="error" role="status">{{error}} <button type="button" @click="refresh"><t-icon name="refresh" size="16px" aria-hidden="true"/>重试</button></p>
<p v-if="!loading&&!error&&!grants.length" class="pc-empty"><t-icon :name="libraries.length||eligible.length?'app':'folder-open'" size="20px" aria-hidden="true"/>{{libraries.length||eligible.length?'尚未授权任何应用。':'暂无可授权给应用的知识库。'}}</p>
<ul v-if="grants.length"><li v-for="g in grants" :key="g.id"><t-icon class="pc-app" name="app" size="20px" aria-hidden="true"/><div class="pc-copy"><strong>{{g.app_name}}</strong><small>{{g.scope_kind==='published'?(eligible.find(x=>x.kb_id===g.kb_id)?.title||'已发布资料'):(libraries.find(x=>x.id===g.kb_id)?.name||'个人文档库')}} · 到期 {{new Date(g.expires_at).toLocaleDateString()}}</small></div><button type="button" data-testid="grant-revoke" @click="askRevoke(g)" :aria-label="'撤销 '+g.app_name" title="撤销授权"><t-icon name="link-unlink" size="16px" aria-hidden="true"/></button></li></ul>
<t-dialog v-if="dialog!=='none'" :visible="true" :close-on-overlay-click="!working" :close-on-esc-keydown="!working" :header="dialog==='new'?'新建应用授权':dialog==='issued'?'连接信息':'撤销授权'" :footer="false" width="min(460px,94vw)" @close="!working&&forget()">
<form v-if="dialog==='new'" class="grant-form" @submit.prevent="issue"><label>应用名称<input data-testid="grant-app" v-model="app" maxlength="40" placeholder="例如：昆小智 2.0" required/></label>
<label>授权范围<select data-testid="grant-scope" :value="scope" @change="setScope(($event.target as HTMLSelectElement).value as ScopeKind)">
<option v-if="libraries.length" value="personal">个人文档库</option><option v-if="eligible.length" value="published">获准转授的已发布资料（只读）</option></select></label>
<label>{{scope==='published'?'已发布资料':'个人文档库'}}<select data-testid="grant-library" v-model="library"><option v-for="k in candidates" :key="k.id" :value="k.id">{{k.name}}</option></select></label>
<fieldset v-for="group in toolGroups" :key="group.name" :disabled="working"><legend>{{group.name}}</legend><label class="check" v-for="(name,key) in group.tools" :key="key"><input type="checkbox" :data-testid="'grant-tool-'+key" v-model="selected" :value="key"/>{{name}}</label></fieldset>
<p>授权有效期为 7 天，仅限所选文档库。</p><button type="submit" data-testid="grant-create" :disabled="!canSave"><t-icon name="check" size="16px" aria-hidden="true"/>创建授权</button></form>
<div v-else-if="dialog==='issued'" class="grant-form"><p>令牌仅在此处显示一次。请保存到应用的凭据设置。</p>
<label>连接地址<input readonly :value="url"/></label><button type="button" @click="copy(url,'地址')"><t-icon name="file-copy" size="16px" aria-hidden="true"/>复制地址</button>
<label>访问令牌<input data-testid="grant-token" readonly :type="shown?'text':'password'" :value="token" autocomplete="off" spellcheck="false"/></label>
<div><button type="button" :aria-label="shown?'隐藏令牌':'显示令牌'" :title="shown?'隐藏令牌':'显示令牌'" @click="shown=!shown"><t-icon :name="shown?'browse-off':'browse'" size="16px" aria-hidden="true"/></button> <button type="button" @click="copy(token,'令牌')"><t-icon name="file-copy" size="16px" aria-hidden="true"/>复制令牌</button></div>
<p v-if="copied" role="status">{{copied}}</p><button data-testid="grant-done" type="button" @click="forget"><t-icon name="check" size="16px" aria-hidden="true"/>完成</button></div>
<div v-else><p>撤销后，「{{revoke?.app_name}}」将不能再使用本次授权。</p><button type="button" @click="forget" :disabled="working">取消</button> <button type="button" data-testid="grant-confirm-revoke" :disabled="working" @click="confirmRevoke"><t-icon name="link-unlink" size="16px" aria-hidden="true"/>确认撤销</button></div>
<p v-if="problem" role="alert">{{problem}}</p></t-dialog></section></template>
<style scoped>.personal-connectors{margin:var(--app-section-gap) 0 0;padding:var(--app-space-4);border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-lg)}.personal-connectors header,.personal-connectors li{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-2)}.personal-connectors h2{font-size:var(--app-text-xl);font-weight:600;margin:0}.personal-connectors header{margin-bottom:var(--app-space-2)}.pc-status,.pc-empty{display:flex;align-items:center;gap:var(--app-space-2);color:var(--td-text-color-secondary);margin:var(--app-space-3) 0 0}.pc-copy{flex:1;min-width:0}.pc-app{flex:none;color:var(--td-text-color-secondary)}.personal-connectors button,.grant-form button{display:inline-flex;align-items:center;justify-content:center;gap:var(--app-space-1)}.personal-connectors li>button{min-width:var(--app-control-h)}.personal-connectors ul{list-style:none;padding:0}.personal-connectors li{justify-content:flex-start;border-bottom:1px solid var(--td-component-stroke);padding:var(--app-space-3) 0}.personal-connectors li:last-child{border-bottom:0}.personal-connectors li small{display:block;color:var(--td-text-color-secondary)}.personal-connectors button,.grant-form button,.grant-form input:not([type=checkbox]),.grant-form select{font:inherit;border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-sm);background:var(--td-bg-color-container);color:inherit;padding:var(--app-space-2) var(--app-space-2);min-height:var(--app-control-h)}.personal-connectors button,.grant-form button{cursor:pointer}.grant-form,.grant-form label{display:grid;gap:var(--app-space-2)}.grant-form{gap:var(--app-space-3)}.grant-form .check{display:flex;align-items:center;gap:var(--app-space-2);min-height:28px}.grant-form fieldset{padding:var(--app-space-2) var(--app-space-3);border:1px solid var(--td-component-stroke);border-radius:var(--app-radius-sm)}.grant-form p{margin:0;color:var(--td-text-color-secondary)}</style>
