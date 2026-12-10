<script setup lang="ts">
import {computed,ref,watch,onBeforeUnmount,onMounted} from 'vue'
import {useRoute} from 'vue-router'
import {useAuthStore} from '@/stores/auth'
import {controlledHttpStatus,getBankReadingCatalog} from '@/api/bankControlled'
import ControlledReader from './ControlledReader.vue'
const route=useRoute(),auth=useAuthStore(),kb=computed(()=>String(route.params.kbId||''))
const title=ref(''),status=ref<'loading'|'ready'|'denied'|'error'>('loading')
let call:AbortController | undefined
function deny(){call?.abort();title.value='';status.value='denied'}
async function load(){
 call?.abort();const request=call=new AbortController();title.value='';status.value='loading'
 if(!kb.value||!auth.currentUserId||!auth.effectiveTenantId){deny();return}
 try{
   const entries=await getBankReadingCatalog(request.signal)
   if(request.signal.aborted)return
   const found=entries.find(row=>row.kb_id===kb.value)
   if(!found){deny();return}
   title.value=found.title;status.value='ready'
 }catch(e){if(!request.signal.aborted)status.value=[401,403,404].includes(controlledHttpStatus(e)??0)?'denied':'error'}
}
function visibility(){if(document.visibilityState==='hidden')deny();else void load()}
watch([kb,()=>auth.currentUserId,()=>auth.effectiveTenantId],load,{immediate:true,flush:'sync'})
onMounted(()=>document.addEventListener('visibilitychange',visibility));onBeforeUnmount(()=>{call?.abort();document.removeEventListener('visibilitychange',visibility)})
</script>
<template><main class="granted-reader" :aria-busy="status==='loading'">
<RouterLink :to="{name:route.query.from==='department'?'departmentWorkspace':'knowledgeBaseList'}">← 返回知识库</RouterLink>
<h1>{{title||'授权资料'}}</h1>
<ControlledReader v-if="status==='ready'" :kb-id="kb" @invalidate-scope="deny"/>
<p v-else role="status">{{ status==='loading'?'正在确认查阅权限…':status==='denied'?'您没有此资料的查阅权限。':'资料暂时无法加载。' }}
<button v-if="status!=='loading'" type="button" @click="load">重新检查</button></p>
</main></template>
<style scoped>.granted-reader{display:flex;flex:1;flex-direction:column;min-width:0;min-height:0;padding:clamp(16px,3vw,44px);gap:var(--app-space-4)}.granted-reader h1{margin:0;font-size:var(--app-page-title);font-weight:650;line-height:1.25;letter-spacing:-.02em}.granted-reader a{width:fit-content;color:#275f45}.granted-reader button{font:inherit;margin-left:var(--app-space-2);min-height:40px}</style>
