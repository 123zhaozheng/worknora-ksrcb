<script setup lang="ts">
import {computed,ref,watch,onMounted,onBeforeUnmount} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {MessagePlugin} from 'tdesign-vue-next'
import {useAuthStore} from '@/stores/auth'
import {useUIStore} from '@/stores/ui'
import {useChatResourcesStore} from '@/stores/chatResources'
import {listKnowledgeBases,deleteKnowledgeBase,duplicateKnowledgeBase,togglePinKnowledgeBase} from '@/api/knowledge-base'
import {listSharedKnowledgeBases} from '@/api/organization'
import {getBankReadingCatalog,getMatchedControlledScope,controlledHttpStatus} from '@/api/bankControlled'
import {useResourcePins} from '@/composables/useResourcePins'
import {useConfirmDelete} from '@/components/settings/useConfirmDelete'
import BankLibraryEditor from './BankLibraryEditor.vue'
import OrdinaryScopedSearch from './controlled/OrdinaryScopedSearch.vue'
type Kind='mine'|'available'|'department'|'granted'
type Target='knowledgeBaseDetail'|'controlledKnowledgeWorkspace'|'grantedLibraryReader'
type Row={id:string;name:string;kind:Kind;target:Target;edit:boolean;native:boolean;isPinned?:boolean;type?:string;department?:string}
const auth=useAuthStore(),ui=useUIStore(),resources=useChatResourcesStore(),route=useRoute(),router=useRouter(),pins=useResourcePins(),confirmDelete=useConfirmDelete()
const headings={all:'全部知识库',mine:'我的知识库',granted:'授权给我',favorites:'我的收藏',recents:'最近使用'}
type Scope=keyof typeof headings
const scope=computed<Scope>(()=>Object.hasOwn(headings,String(route.query.scope))?route.query.scope as Scope:'all')
const query=computed({get:()=>String(route.query.q||''),set:(v:string)=>{void router.replace({query:{...route.query,q:v||undefined}})}})
const order=ref('default'), rows=ref<Row[]>([]),failures=ref<string[]>([]),busy=ref(false)
const listLabel:Record<Kind,string>={mine:'我创建的知识库',available:'其他可用知识库',department:'本部门知识库',granted:'授权给我'}
let request:AbortController|undefined
async function load(syncShelf=false){
 request?.abort();const call=request=new AbortController();rows.value=[];failures.value=[];busy.value=true
 const user=auth.currentUserId,tenant=auth.effectiveTenantId
 if(!user||!tenant){busy.value=false;return}
 const local:Row[]=[],shared:Row[]=[],policy:Row[]=[],reads:Row[]=[],errors:string[]=[]
 await Promise.all([
  listKnowledgeBases().then(r=>{if(!r.success||!Array.isArray(r.data))throw Error();for(const kb of r.data){if(!kb.id||!kb.name)continue;const own=kb.creator_id===user;local.push({id:kb.id,name:kb.name,kind:own?'mine':'available',target:'knowledgeBaseDetail',edit:auth.hasRole('admin')||own&&auth.hasRole('contributor'),native:true,isPinned:!!kb.is_pinned,type:kb.type})}}).catch(()=>errors.push('我的知识库')),
  listSharedKnowledgeBases().then(r=>{if(!r.success||!Array.isArray(r.data))throw Error();for(const share of r.data){const kb=share.knowledge_base;if(kb?.id&&kb.name)shared.push({id:kb.id,name:kb.name,kind:'granted',target:'knowledgeBaseDetail',edit:share.permission==='admin',native:true,type:kb.type})}}).catch(()=>errors.push('历史授权')),
  getMatchedControlledScope(tenant,call.signal).then(({identity,workspaces})=>{for(const w of workspaces)policy.push({id:w.kb_id,name:w.name,kind:w.department?.id&&w.department.id===identity.department?.id?'department':'granted',department:w.department?.name,target:'controlledKnowledgeWorkspace',edit:false,native:false})}).catch(e=>{if(![403,404].includes(controlledHttpStatus(e)??0))errors.push('部门目录')}),
  getBankReadingCatalog(call.signal).then(libs=>{for(const kb of libs)reads.push({id:kb.kb_id,name:kb.title,kind:'granted',target:'grantedLibraryReader',edit:false,native:false})}).catch(e=>{if(![403,404].includes(controlledHttpStatus(e)??0))errors.push('查阅授权')}),
 ])
 if(call.signal.aborted)return
 const byId=new Map<string,Row>()
 // A protected representation wins over any historical native projection.
 for(const row of [...policy,...reads,...local,...shared])if(!byId.has(row.id))byId.set(row.id,row)
 rows.value=[...byId.values()];failures.value=errors;busy.value=false
 if(syncShelf)void resources.ensureKnowledgeBases(true).catch(()=>{})
}
const recent=computed(()=>new Map(pins.recents.value.filter(x=>x.type==='kb').map(x=>[x.id,x.ts])))
const visible=computed(()=>rows.value.filter(r=>{
 if(scope.value==='mine'&&r.kind!=='mine'||scope.value==='granted'&&r.kind!=='granted'||scope.value==='favorites'&&!pins.isFavorite('kb',r.id)||scope.value==='recents'&&!recent.value.has(r.id))return false
 return r.name.toLocaleLowerCase().includes(query.value.trim().toLocaleLowerCase())
}).sort((a,b)=>scope.value==='recents'?(recent.value.get(b.id)||0)-(recent.value.get(a.id)||0):order.value==='name'?a.name.localeCompare(b.name,'zh-CN'):Number(!!b.isPinned)-Number(!!a.isPinned)))
const groups=computed(()=>scope.value==='recents'?[{kind:'recents',label:'',items:visible.value}]:(Object.keys(listLabel) as Kind[]).map(kind=>({kind,label:listLabel[kind],items:visible.value.filter(r=>r.kind===kind)})).filter(g=>g.items.length))
const menu=ref(''),working=ref(false)
function visit(row:Row){pins.touchRecent('kb',row.id)}
async function mutate(run:()=>Promise<any>){if(working.value)return;const current=request;menu.value='';working.value=true;try{const r=await run();if(!r?.success)throw Error();if(current===request)await load(true)}catch{if(current===request)MessagePlugin.error('操作未完成，请刷新后重试。')}finally{working.value=false}}
function remove(r:Row){menu.value='';const current=request;confirmDelete({title:'删除知识库',body:'确认删除「'+r.name+'」？此操作无法撤销。',onConfirm:async()=>{if(current===request)await mutate(()=>deleteKnowledgeBase(r.id))}})}
async function saved(id:string){resources.invalidateKnowledgeBaseDetail(id);await load(true);if(id&&rows.value.some(r=>r.id===id))void router.push({name:'knowledgeBaseDetail',params:{kbId:id}})}
function refreshVisible(){if(document.visibilityState==='visible')void load();else{request?.abort();rows.value=[];menu.value=''}}
watch([()=>auth.currentUserId,()=>auth.effectiveTenantId],()=>{menu.value='';void load()},{immediate:true,flush:'sync'})
onMounted(()=>document.addEventListener('visibilitychange',refreshVisible));onBeforeUnmount(()=>{request?.abort();document.removeEventListener('visibilitychange',refreshVisible)})
</script>
<template><main class="bank-books" aria-labelledby="books-title" @keydown.esc="menu=''">
<header><div><h1 id="books-title">{{headings[scope]}}</h1></div>
<button v-if="auth.hasRole('contributor')" data-guide="kb-list-create" class="primary" type="button" @click="ui.openCreateKB('document')"><t-icon name="folder-add"/>新建知识库</button></header>
<div class="tools"><label class="filter"><t-icon name="search"/><input v-model="query" type="search" placeholder="查找知识库" aria-label="查找知识库"></label><select v-model="order" aria-label="排序" :disabled="scope==='recents'"><option value="default">默认排序</option><option value="name">按名称</option></select></div>
<OrdinaryScopedSearch v-if="scope==='all'"/>
<div v-if="busy" role="status">正在读取知识库…</div><div v-else-if="failures.length" role="status">{{failures.join('、')}} 暂时无法加载。 <button type="button" @click="load()">重试</button></div>
<p v-if="!busy&&!failures.length&&!visible.length" role="status">{{query?'没有匹配的知识库。':scope==='granted'?'还没有授予您的知识库。':scope==='favorites'?'尚未收藏知识库。':scope==='recents'?'还没有浏览记录。':'暂无知识库。'}}</p>
<section v-for="g in groups" :key="g.kind"><h2 v-if="g.label">{{g.label}} <small>{{g.items.length}}</small></h2>
<ul><li v-for="r in g.items" :key="r.id"><RouterLink :to="{name:r.target,params:{kbId:r.id}}" @click="visit(r)">
<span class="book-glyph"><t-icon :name="r.type==='faq'?'chat-bubble-help':'book'" size="21px"/></span><span class="book-name">{{r.name}}<small v-if="r.department">{{r.department}}</small></span></RouterLink>
<button v-if="r.native" class="tool" type="button" :aria-label="pins.isFavorite('kb',r.id)?'取消收藏':'收藏'" :aria-pressed="pins.isFavorite('kb',r.id)" @click="pins.toggleFavorite('kb',r.id)"><t-icon :name="pins.isFavorite('kb',r.id)?'star-filled':'star'"/></button>
<button v-if="r.native" class="tool" type="button" aria-label="更多操作" :aria-expanded="menu===r.id" @click="menu=menu===r.id?'':r.id"><t-icon name="ellipsis"/></button>
<div v-if="menu===r.id" class="row-actions"><button type="button" @click="mutate(()=>togglePinKnowledgeBase(r.id))">{{r.isPinned?'取消置顶':'置顶'}}</button>
<button v-if="r.kind==='mine'&&auth.hasRole('contributor')" type="button" @click="mutate(()=>duplicateKnowledgeBase(r.id))">复制知识库</button>
<button v-if="r.edit" type="button" @click="menu='';ui.openKBSettings(r.id)">编辑知识库</button><button v-if="r.edit&&r.kind!=='granted'" type="button" @click="remove(r)">删除知识库</button></div></li></ul></section>
<BankLibraryEditor :visible="ui.showKBEditorModal" :mode="ui.kbEditorMode" :kb-id="ui.currentKBId||undefined" :initial-type="ui.kbEditorType" @update:visible="v=>{if(!v)ui.closeKBEditor()}" @success="saved"/>
</main></template>
<style scoped>
.bank-books{box-sizing:border-box;min-height:0;min-width:0;width:100%;overflow:auto;padding:clamp(18px,3.4vw,52px);color:var(--library-ink,#20362b);background:var(--library-paper,#fff)}
.bank-books header,.tools,.bank-books li,.filter,.bank-books li>a{display:flex;align-items:center;gap:12px}.bank-books header{justify-content:space-between;flex-wrap:wrap}
.bank-books h1{font-size:clamp(24px,2.5vw,34px);font-weight:600;line-height:1.2;margin:0}.tools{margin:28px 0 20px;flex-wrap:wrap}.filter{border:1px solid var(--library-line,#d9e1dd);border-radius:7px;padding:0 10px}.filter input{outline:0;background:transparent;border:0;font:inherit;padding:8px 0;min-height:35px;width:min(215px,51vw);color:inherit}.filter:focus-within{outline:2px solid #38704d}.bank-books button,.tools select{font:inherit;cursor:pointer;background:transparent;color:inherit;border:1px solid var(--library-line,#d9e1dd);min-height:36px;border-radius:6px;padding:4px 10px}.bank-books .primary{background:#265f44;color:white;border:0;display:flex;align-items:center;gap:8px;padding:8px 13px}
.bank-books h2{font-size:14px;color:var(--library-muted,#53645b);margin:20px 0 5px}.bank-books small{font-weight:400;font-size:12px;color:var(--library-muted,#53645b)}.bank-books ul{margin:0;padding:0;list-style:none}.bank-books li{position:relative;min-height:61px;border-bottom:1px solid var(--library-line,#e4e9e6);gap:3px}.bank-books li>a{flex:1;min-width:0;text-decoration:none;color:inherit;padding:8px 0}.book-glyph{display:grid;place-items:center;width:36px;height:37px;flex-shrink:0;background:#e3f0e8;color:#326448;border-radius:6px}.book-name{overflow-wrap:anywhere;display:grid;gap:3px}.bank-books .tool{border:0;min-width:36px}.bank-books button:hover,.bank-books li>a:hover{text-decoration:underline}.bank-books :focus-visible{outline:2px solid #39724e;outline-offset:2px}.row-actions{position:absolute;right:0;top:90%;z-index:2;background:var(--library-paper,#fff);padding:6px;border:1px solid var(--library-line,#ddd);border-radius:8px;box-shadow:0 3px 14px #172f2119;display:grid}.row-actions button{text-align:left;border:0}
</style>
