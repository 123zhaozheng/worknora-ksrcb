<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { controlledHttpStatus,getMatchedControlledScope, type ControlledWorkspace, type ControlledIdentity } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import { isVisibilityRefusal } from './readOutcome'
import { useControlledLabels } from './labels'
import ControlledReader from './ControlledReader.vue'
import ControlledScopeDetails from './ControlledScopeDetails.vue'
import ControlledPublication from './ControlledPublication.vue'

const auth=useAuthStore(), route=useRoute(), labels=useControlledLabels()
const kbId=computed(() => typeof route.params.kbId==='string' ? route.params.kbId : '')
const workspace=shallowRef<ControlledWorkspace|null>(null)
const identity=shallowRef<ControlledIdentity|null>(null)
const loading=ref(false), scopeDenied=ref(false)
const pane=ref<'reading'|'publication'>('reading')
const hasOpenedReader=ref(false)
const readerScopeUnverified=ref(false)
const publicationBlocked=ref(false)
const publicationNotice=ref<HTMLElement|null>(null)
const canPublish=computed(() => Boolean(workspace.value?.can_author||workspace.value?.can_review))
let loadCall:AbortController|undefined

async function load(afterPublicationDenial=false) {
  loadCall?.abort()
  const call=loadCall=new AbortController()
  workspace.value=null;identity.value=null;hasOpenedReader.value=false;readerScopeUnverified.value=false;loading.value=false
  publicationBlocked.value=afterPublicationDenial;scopeDenied.value=false
  if (!auth.currentUserId||!auth.effectiveTenantId||!kbId.value) return
  const requested=kbId.value
  const tenant=auth.effectiveTenantId
  loading.value=true
  try {
    const { identity: receipt, workspaces: scopes }=await getMatchedControlledScope(tenant,call.signal)
    if (call.signal.aborted) return
    const eligible=scopes.find(scope => scope.kb_id===requested)
    if (!eligible) {scopeDenied.value=true;return}
    pane.value=eligible.can_read && (afterPublicationDenial || !(route.query.panel==='publication'&&(eligible.can_author||eligible.can_review)))
      ? 'reading' : 'publication'
    hasOpenedReader.value=pane.value==='reading'
    workspace.value=eligible;identity.value=receipt
  } catch(error) {
    if(!call.signal.aborted)scopeDenied.value=isVisibilityRefusal(controlledHttpStatus(error))
    // No fallback to native library details and no name supplied by the URL.
  } finally {
    if (!call.signal.aborted) loading.value=false
  }
}
function invalidateReaderScope() {
  readerScopeUnverified.value=true
  workspace.value=null;identity.value=null
  pane.value='reading'
}
function invalidatePublicationScope() {
  void load(true)
  void nextTick(() => publicationNotice.value?.focus({preventScroll:true}))
}
function showPublication() {
  publicationBlocked.value=false
  pane.value='publication'
}
async function verifyReadScope(signal:AbortSignal) {
  const tenant=auth.effectiveTenantId,user=auth.currentUserId,requested=kbId.value
  if (!tenant||!user||!requested) throw new Error('No current controlled workspace')
  const {identity,workspaces}=await getMatchedControlledScope(tenant,signal)
  const eligible=workspaces.find(scope => scope.kb_id===requested&&scope.can_read)
  if (signal.aborted||tenant!==auth.effectiveTenantId||user!==auth.currentUserId||requested!==kbId.value) {
    throw new Error('Current controlled reading scope could not be confirmed')
  }
  if (!eligible) throw Object.assign(new Error('Current controlled scope is unavailable'),{$httpStatus:403})
  if (identity.policy_revision<=0) throw new Error('Current policy revision could not be confirmed')
  return {workspace:eligible,identity,revision:identity.policy_revision}
}
function confirmReaderScope(authorized:ControlledWorkspace, receipt:ControlledIdentity) {
  workspace.value=authorized;identity.value=receipt
  readerScopeUnverified.value=false
}
function showReader() { hasOpenedReader.value=true;pane.value='reading' }
watch([kbId,() => auth.currentUserId,() => auth.effectiveTenantId],() => load(),{immediate:true,flush:'sync'})
onBeforeUnmount(() => loadCall?.abort())
</script>

<template>
  <main class="controlled-workspace" :aria-busy="loading">
    <header class="controlled-workspace__row">
      <router-link :to="{name:'knowledgeBaseList'}"><t-icon name="chevron-left" size="18px" />{{ labels.back }}</router-link>
      <h1>{{ workspace?.name||labels.libraries }}</h1>
    </header>
    <ControlledScopeDetails v-if="workspace" :workspace="workspace" explain-catalog
      :current-department="identity?.department?.name" />
    <p v-if="publicationBlocked" ref="publicationNotice" role="status" tabindex="-1">{{ labels.publicationDenied }}</p>
    <p v-if="loading" role="status">{{ labels.loading }}</p>
    <div v-else-if="!workspace&&!readerScopeUnverified" role="status">
      <p>{{ labels.unavailable }}</p>
      <p v-if="scopeDenied">{{ labels.accessContact }}</p>
      <t-button type="button" variant="outline" @click="load()">{{ labels.retry }}</t-button>
    </div>
    <template v-else>
      <div v-if="workspace?.can_read&&canPublish" class="controlled-workspace__row" role="group" :aria-label="labels.libraries">
        <t-button type="button" :variant="pane==='reading'?'base':'outline'" :aria-pressed="pane==='reading'"
          @click="showReader">{{ labels.read }}</t-button>
        <t-button type="button" :variant="pane==='publication'?'base':'outline'" :aria-pressed="pane==='publication'"
          @click="showPublication">{{ labels.publications }}</t-button>
      </div>
      <ControlledReader v-if="hasOpenedReader&&(workspace?.can_read||readerScopeUnverified)" v-show="pane==='reading'"
        :kb-id="kbId" :verify-read-scope="verifyReadScope" @invalidate-scope="invalidateReaderScope" @confirm-scope="confirmReaderScope" />
      <t-button v-if="publicationBlocked&&canPublish&&pane==='publication'" type="button" variant="outline" @click="showPublication">
        {{ labels.reopenPublication }}
      </t-button>
      <ControlledPublication v-if="canPublish&&pane==='publication'&&!publicationBlocked" :kb-id="kbId"
        @invalidate-scope="invalidatePublicationScope" />
    </template>
  </main>
</template>

<style scoped>
.controlled-workspace { display:flex; flex-direction:column; flex:1; min-width:0; min-height:0; overflow:hidden;
  padding:var(--app-space-5); gap:var(--app-space-3); }
.controlled-workspace__row { display:flex; align-items:center; flex-wrap:wrap; gap:var(--app-space-2); }
.controlled-workspace h1 { flex:1 1 14rem; overflow-wrap:anywhere; margin:0; font-size:var(--app-text-3xl); }
.controlled-workspace a { display:inline-flex; align-items:center; min-height:44px; text-decoration:none; color:var(--td-brand-color); }
.controlled-workspace a:focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
@media(max-width:720px) {
  .controlled-workspace { padding:var(--app-space-3); gap:var(--app-space-2); }
  .controlled-workspace h1 { flex-basis:100%; }
  .controlled-workspace__row :deep(button) { min-height:44px; }
}
</style>
