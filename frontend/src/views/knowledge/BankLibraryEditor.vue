<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {useAuthStore} from '@/stores/auth'
import {useChatResourcesStore} from '@/stores/chatResources'
import {createKnowledgeBase,getKnowledgeBaseById,updateKnowledgeBase} from '@/api/knowledge-base'
import {selectInitialModelId} from '@/utils/modelDefaults'
import KnowledgeBaseEditorModal from './KnowledgeBaseEditorModal.vue'
const props=defineProps<{visible:boolean;mode:'create'|'edit';kbId?:string;initialType?:'document'|'faq'}>()
const emit=defineEmits<{'update:visible':[value:boolean];success:[id:string]}>()
const auth=useAuthStore(),resources=useChatResourcesStore()
const adminEdit=computed(()=>auth.isSystemAdmin&&props.mode==='edit')
const name=ref(''),description=ref(''),kind=ref<'document'|'faq'>('document'),ready=ref(false),saving=ref(false),err=ref('')
let generation=0
async function load(){
 const gen=++generation;name.value='';description.value='';kind.value=props.initialType||'document';ready.value=false;saving.value=false;err.value=''
 if(!props.visible||adminEdit.value)return
 if(props.mode==='create'){ready.value=true;return}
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
   let id=props.kbId
   if(props.mode==='create'){
     let defaults:{embedding_model_id?:string;summary_model_id?:string}={}
     try{await resources.ensureModels();defaults={embedding_model_id:selectInitialModelId(resources.allModels,'Embedding')||undefined,summary_model_id:selectInitialModelId(resources.allModels,'KnowledgeQA')||undefined}}catch{/* A model is not required to make an empty library. */}
     if(gen!==generation)return
     const r=await createKnowledgeBase({...fields,...defaults,type:kind.value});if(!r.success||!r.data?.id)throw Error();id=r.data.id
   }else{if(!id)throw Error();const r=await updateKnowledgeBase(id,fields);if(!r.success)throw Error()}
   if(id&&gen===generation){emit('update:visible',false);emit('success',id)}
 }catch{if(gen===generation)err.value='未能保存，请重试。'}finally{if(gen===generation)saving.value=false}
}
</script>
<template><KnowledgeBaseEditorModal v-if="adminEdit && visible" v-bind="props" @update:visible="emit('update:visible',$event)" @success="emit('success',$event)"/>
<t-dialog v-else-if="visible" :visible="visible" :header="mode==='create'?'新建知识库':'编辑知识库'" width="min(420px,94vw)"
:confirm-btn="{content:'保存',disabled:!ready||!name.trim(),loading:saving}" :cancel-btn="{content:'取消',disabled:saving}" :close-on-overlay-click="!saving" @close="!saving && emit('update:visible',false)" @confirm="save">
<form class="library-form" @submit.prevent="save">
<label>名称<input v-model="name" autofocus required maxlength="50" :disabled="!ready||saving"/></label>
<label v-if="mode==='create'">类型<select v-model="kind" :disabled="saving"><option value="document">文档库</option><option value="faq">常见问答库</option></select></label>
<label>说明（选填）<textarea v-model="description" rows="2" maxlength="200" :disabled="!ready||saving"/></label>
<p v-if="err" role="alert">{{err}} <button v-if="!ready" type="button" @click="load">重试</button></p><p v-else-if="!ready" role="status">正在读取…</p>
</form></t-dialog></template>
<style scoped>.library-form,.library-form label{display:grid;gap:var(--app-space-2)}.library-form{gap:var(--app-space-4)}.library-form input,.library-form select,.library-form textarea{box-sizing:border-box;font:inherit;border:1px solid #cbd4ce;border-radius:var(--app-radius-sm);padding:var(--app-space-2);min-height:40px;max-width:100%;color:inherit;background:var(--td-bg-color-container)}.library-form :focus-visible{outline:2px solid #326549;outline-offset:2px}</style>
