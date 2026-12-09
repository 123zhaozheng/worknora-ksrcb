<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { getControlledIdentity, getControlledWorkspaces, type ControlledIdentity, type ControlledWorkspace } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import { useControlledLabels } from './labels'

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
  return workspaces.value.filter(w => !term||w.name.toLocaleLowerCase().includes(term))
})

async function load() {
  loadCall?.abort()
  const call=loadCall=new AbortController()
  workspaces.value=[];identity.value=null;loading.value=false
  if (!auth.currentUserId||!auth.effectiveTenantId) return
  const tenant=auth.effectiveTenantId
  loading.value=true
  await Promise.allSettled([
    getControlledWorkspaces(call.signal).then(reply => { if (!call.signal.aborted) workspaces.value=reply }),
    getControlledIdentity(call.signal).then(reply => {
      if (!call.signal.aborted&&String(reply.tenant_id)===String(tenant)) identity.value=reply
    }),
  ])
  if (!call.signal.aborted) loading.value=false
}
watch([() => auth.currentUserId,() => auth.effectiveTenantId],load,{immediate:true,flush:'sync'})
watch(() => matches.value.length,count => emit('count',count),{immediate:true})
onBeforeUnmount(() => { loadCall?.abort();emit('count',0) })
</script>

<template>
  <section v-if="matches.length||(identity?.administrator&&!query.trim())" class="controlled-catalog"
    :aria-busy="loading" aria-labelledby="controlled-catalog-title">
    <h2 id="controlled-catalog-title">{{ labels.libraries }}</h2>
    <p v-if="identity?.administrator">
      {{ labels.administrator }} · {{ labels.policyVersion }} {{ identity.policy_revision }}
    </p>
    <ul v-if="matches.length">
      <li v-for="w in matches" :key="w.kb_id">
        <router-link :to="{name:'controlledKnowledgeWorkspace',params:{kbId:w.kb_id}}">
          <strong>{{ w.name }}</strong>
          <span><small v-if="w.can_read">{{ labels.canRead }}</small>
            <small v-if="w.can_author">{{ labels.author }}</small><small v-if="w.can_review">{{ labels.reviewer }}</small></span>
        </router-link>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.controlled-catalog { padding:var(--app-space-2) 0 var(--app-space-4); }
.controlled-catalog h2 { margin:0 0 var(--app-space-2); font-size:var(--app-text-xl); }
.controlled-catalog ul { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,14rem),1fr));
  list-style:none; gap:var(--app-space-2); padding:0; margin:0; }
.controlled-catalog a { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; min-height:44px;
  gap:var(--app-space-2); padding:var(--app-space-2); text-decoration:none; overflow-wrap:anywhere;
  color:var(--td-text-color-primary); background:var(--td-bg-color-container); border:1px solid var(--td-component-stroke); border-radius:var(--app-radius-sm); }
.controlled-catalog a:hover { background:var(--td-bg-color-container-hover); }
.controlled-catalog a:focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
.controlled-catalog small { color:var(--td-text-color-secondary); margin-inline-end:var(--app-space-2); }
</style>
