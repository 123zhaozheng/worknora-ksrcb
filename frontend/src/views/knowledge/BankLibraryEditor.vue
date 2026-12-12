<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useAuthStore} from '@/stores/auth'
import CreateLibraryDialog from './CreateLibraryDialog.vue'
import {getKnowledgeBaseById,updateKnowledgeBase} from '@/api/knowledge-base'
import KnowledgeBaseEditorModal from './KnowledgeBaseEditorModal.vue'
const props=defineProps<{visible:boolean;mode:'create'|'edit';kbId?:string;initialType?:'document'|'faq'}>()
const emit=defineEmits<{'update:visible':[value:boolean];success:[id:string]}>()
const auth=useAuthStore()
const adminEdit=computed(()=>auth.isSystemAdmin&&props.mode==='edit')
const name=ref(''),description=ref(''),ready=ref(false),saving=ref(false),err=ref('')
let generation=0
async function load(){
 const gen=++generation;name.value='';description.value='';ready.value=false;saving.value=false;err.value=''
 if(!props.visible||adminEdit.value)return
 if(props.mode==='create')return
 if(!props.kbId)return
 try{const r=await getKnowledgeBaseById(props.kbId);if(gen!==generation)return;if(!r.success||r.data?.id!==props.kbId)throw Error()
   name.value=r.data.name;description.value=r.data.description||'';ready.value=true
 }catch{if(gen===generation)err.value='无法读取知识库信息。'}
}
watch([()=>props.visible,()=>props.mode,()=>props.kbId,adminEdit,()=>auth.currentUserId,()=>auth.effectiveTenantId],load,{immediate:true,flush:'sync'})
async function save(){
 if(!ready.value||saving.value||!name.value.trim())return
 const gen=generation,fields={name:name.value.trim(),description:description.value.trim()}
 err.value='';saving.value=true
 try{
   const id=props.kbId
   if(!id)return
   const r=await updateKnowledgeBase(id,fields)
   if(!r.success)throw Error()
   if(gen===generation){emit('update:visible',false);emit('success',id)}
 }catch{if(gen===generation)err.value='未能保存，请重试。'}finally{if(gen===generation)saving.value=false}
}
</script>
<template>
<CreateLibraryDialog v-if="visible && mode==='create'" :initial-type="initialType"
  @close="emit('update:visible',false)" @success="id=>{emit('update:visible',false);emit('success',id)}"/>
<KnowledgeBaseEditorModal v-else-if="adminEdit && visible" v-bind="props" @update:visible="emit('update:visible',$event)" @success="emit('success',$event)"/>
<t-dialog attach="body" placement="center" v-else :visible="visible" destroy-on-close header="编辑知识库" width="min(420px,94vw)"
:confirm-btn="{content:'保存',disabled:!ready||!name.trim(),loading:saving}" :cancel-btn="{content:'取消',disabled:saving}" :close-on-overlay-click="!saving" @close="!saving && emit('update:visible',false)" @confirm="save">
<form class="library-form" @submit.prevent="save">
<label>名称<input v-model="name" autofocus required maxlength="50" :disabled="!ready||saving"/></label>
<label>说明（选填）<textarea v-model="description" rows="2" maxlength="200" :disabled="!ready||saving"/></label>
<p v-if="err" role="alert">{{err}} <button v-if="!ready" type="button" @click="load">重试</button></p><p v-else-if="!ready" role="status">正在读取…</p>
</form></t-dialog></template>
<style scoped>.library-form,.library-form label{display:grid;gap:var(--app-space-2)}.library-form{gap:var(--app-space-4)}.library-form input,.library-form select,.library-form textarea{box-sizing:border-box;font:inherit;border:1px solid var(--app-line-strong);border-radius:var(--app-radius-sm);padding:var(--app-space-2);min-height:40px;max-width:100%;color:inherit;background:var(--td-bg-color-container)}.library-form :focus-visible{outline:2px solid var(--app-ink);outline-offset:2px}</style>
