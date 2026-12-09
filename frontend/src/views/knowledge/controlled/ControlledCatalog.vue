<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { getMatchedControlledScope, type ControlledIdentity, type ControlledWorkspace } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import { useControlledLabels } from './labels'
import ControlledScopeDetails from './ControlledScopeDetails.vue'

const props=defineProps<{query:string}>()
const emit=defineEmits<{count:[count:number]}>()
const labels=useControlledLabels()
const auth=useAuthStore()
const workspaces=shallowRef<ControlledWorkspace[]>([])
const identity=shallowRef<ControlledIdentity|null>(null)
const loading=ref(false)
let loadCall:AbortController|undefined
const matches=computed(() => {
  const term=props.query.trim().toLocaleLowerCase()
  return workspaces.value.filter(w => !term || [w.name,w.department?.name]
    .some(text => text?.toLocaleLowerCase().includes(term)))
})

async function load() {
  loadCall?.abort()
  const call=loadCall=new AbortController()
  workspaces.value=[];identity.value=null;loading.value=false
  if (!auth.currentUserId||!auth.effectiveTenantId) return
  const tenant=auth.effectiveTenantId
  loading.value=true
  try {
    const reply=await getMatchedControlledScope(tenant,call.signal)
    if (!call.signal.aborted) { workspaces.value=reply.workspaces;identity.value=reply.identity }
  } catch {
    // Preserve the unrelated native list; there is no verified controlled data.
  } finally {
    if (!call.signal.aborted) loading.value=false
  }
}
watch([() => auth.currentUserId,() => auth.effectiveTenantId],load,{immediate:true,flush:'sync'})
watch(() => matches.value.length,count => emit('count',count),{immediate:true})
onBeforeUnmount(() => { loadCall?.abort();emit('count',0) })
</script>

<template>
  <section v-if="matches.length||(!query.trim()&&(identity?.employee||identity?.administrator))" class="controlled-catalog"
    :aria-busy="loading" aria-labelledby="controlled-catalog-title">
    <h2 id="controlled-catalog-title">{{ labels.libraries }}</h2>
    <div v-if="identity" class="controlled-catalog__identity">
      <p v-if="identity.department?.name"><strong>{{ labels.myDepartment }}：</strong>{{ identity.department.name }}</p>
      <p v-if="identity.administrator">{{ labels.administrator }} · {{ labels.policyVersion }} {{ identity.policy_revision }}</p>
    </div>
    <ul v-if="matches.length">
      <li v-for="w in matches" :key="w.kb_id">
        <h3><router-link :to="{name:'controlledKnowledgeWorkspace',params:{kbId:w.kb_id}}">{{ w.name }}</router-link></h3>
        <ControlledScopeDetails :workspace="w" />
      </li>
    </ul>
    <p v-else role="status">{{ labels.none }}</p>
  </section>
</template>

<style scoped>
.controlled-catalog { padding:var(--app-space-2) 0 var(--app-space-4); }
.controlled-catalog h2 { margin:0 0 var(--app-space-2); font-size:var(--app-text-xl); }
.controlled-catalog ul { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,14rem),1fr));
  list-style:none; gap:var(--app-space-2); padding:0; margin:0; }
.controlled-catalog li { min-width:0; padding:var(--app-space-3); background:var(--td-bg-color-container);
  border:1px solid var(--td-component-stroke); border-radius:var(--app-radius-sm); }
.controlled-catalog h3 { margin:0; font-size:var(--app-text-lg); }
.controlled-catalog a { display:inline-flex; align-items:center; min-height:44px; max-width:100%; text-decoration:none;
  overflow-wrap:anywhere; color:var(--td-text-color-primary); }
.controlled-catalog a:hover { text-decoration:underline; }
.controlled-catalog a:focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
.controlled-catalog__identity { display:flex; flex-wrap:wrap; gap:var(--app-space-2) var(--app-space-4);
  padding-block-end:var(--app-space-2); color:var(--td-text-color-secondary); }
.controlled-catalog__identity p { margin:0; overflow-wrap:anywhere; }
</style>
