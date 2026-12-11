<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getControlledWorkspacesAcross, getMatchedControlledScope, libraryWorkspaceOf, type ControlledWorkspace, type ControlledIdentity } from '@/api/bankControlled'
import { useAuthStore } from '@/stores/auth'
import { useControlledLabels } from './labels'
import { useDepartmentLabels } from '../../department/labels'
import ControlledReader from './ControlledReader.vue'
import ControlledScopeDetails from './ControlledScopeDetails.vue'
import ControlledPublication from './ControlledPublication.vue'

const auth=useAuthStore(), route=useRoute(), labels=useControlledLabels()
const deptLabels=useDepartmentLabels()
const fromDepartment=computed(() => route.query.from==='department')
const kbId=computed(() => typeof route.params.kbId==='string' ? route.params.kbId : '')
const workspace=shallowRef<ControlledWorkspace|null>(null)
const identity=shallowRef<ControlledIdentity|null>(null)
const loading=ref(false)
const pane=ref<'reading'|'publication'>('reading')
const hasOpenedReader=ref(false)
const readerScopeUnverified=ref(false)
const publicationBlocked=ref(false)
const publicationNotice=ref<HTMLElement|null>(null)
const canPublish=computed(() => Boolean(workspace.value?.can_author||workspace.value?.can_review))
let loadCall:AbortController|undefined

// A department library may belong to another workspace the user is a member of.
// Use the one learned from the listing that linked here, or look it up once.
async function libraryWorkspace(kb:string, signal:AbortSignal) {
  const known=libraryWorkspaceOf(kb)
  if (known) return known
  const home=String(auth.effectiveTenantId)
  const others=(auth.memberships??[]).map(m => m.tenant_id).filter(id => String(id)!==home)
  if (others.length) {
    const found=(await getControlledWorkspacesAcross(others,signal)).find(row => row.kb_id===kb)
    if (found?.tenant_id) return String(found.tenant_id)
  }
  return home
}

async function load(afterPublicationDenial=false) {
  loadCall?.abort()
  const call=loadCall=new AbortController()
  workspace.value=null;identity.value=null;hasOpenedReader.value=false;readerScopeUnverified.value=false;loading.value=false
  publicationBlocked.value=afterPublicationDenial
  if (!auth.currentUserId||!auth.effectiveTenantId||!kbId.value) return
  const requested=kbId.value
  loading.value=true
  try {
    const tenant=await libraryWorkspace(requested,call.signal)
    const { identity: receipt, workspaces: scopes }=await getMatchedControlledScope(tenant,call.signal)
    if (call.signal.aborted) return
    const eligible=scopes.find(scope => scope.kb_id===requested)
    if (!eligible) return
    pane.value=eligible.can_read && (afterPublicationDenial || !(route.query.panel==='publication'&&(eligible.can_author||eligible.can_review)))
      ? 'reading' : 'publication'
    hasOpenedReader.value=pane.value==='reading'
    workspace.value=eligible;identity.value=receipt
  } catch {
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
  const home=auth.effectiveTenantId,user=auth.currentUserId,requested=kbId.value
  if (!home||!user||!requested) throw new Error('No current controlled workspace')
  const tenant=await libraryWorkspace(requested,signal)
  const {identity,workspaces}=await getMatchedControlledScope(tenant,signal)
  const eligible=workspaces.find(scope => scope.kb_id===requested&&scope.can_read)
  if (signal.aborted||home!==auth.effectiveTenantId||user!==auth.currentUserId||requested!==kbId.value||
      !eligible||identity.policy_revision<=0) {
    throw new Error('Current controlled reading scope could not be confirmed')
  }
  return {workspace:eligible,identity,revision:identity.policy_revision}
}
function confirmReaderScope(authorized:ControlledWorkspace, receipt:ControlledIdentity) {
  workspace.value=authorized;identity.value=receipt
  readerScopeUnverified.value=false
}
// Coming back from drafts remounts the reader: a version approved there may
// now be published, and the earlier list would hide it.
const readerKey=ref(0)
function showReader() {
  if (pane.value==='publication') readerKey.value++
  hasOpenedReader.value=true;pane.value='reading'
}
watch([kbId,() => auth.currentUserId,() => auth.effectiveTenantId],() => load(),{immediate:true,flush:'sync'})
onBeforeUnmount(() => loadCall?.abort())
</script>

<template>
  <main class="controlled-workspace" :aria-busy="loading">
    <header class="controlled-workspace__head">
      <router-link class="controlled-workspace__back" :to="fromDepartment ? {name:'departmentWorkspace',query:{view:'access'}} : {name:'knowledgeBaseList'}"><t-icon name="chevron-left" size="15px" />{{ fromDepartment ? deptLabels.workspace : labels.back }}</router-link>
      <div class="controlled-workspace__title">
        <h1>{{ workspace?.name||labels.libraries }}</h1>
        <ControlledScopeDetails v-if="workspace" :workspace="workspace" explain-catalog
          :current-department="identity?.department?.name" />
      </div>
    </header>
    <p v-if="publicationBlocked" ref="publicationNotice" role="status" tabindex="-1">{{ labels.publicationDenied }}</p>
    <p v-if="loading" role="status" class="controlled-workspace__status"><t-loading size="16px" />{{ labels.loading }}</p>
    <div v-else-if="!workspace&&!readerScopeUnverified" role="status">
      <p>{{ labels.unavailable }}</p>
      <t-button type="button" variant="outline" @click="load()"><template #icon><t-icon name="refresh" /></template>{{ labels.retry }}</t-button>
    </div>
    <template v-else>
      <div v-if="workspace?.can_read&&canPublish" class="controlled-workspace__tabs" role="group" :aria-label="labels.libraries">
        <button type="button" :aria-pressed="pane==='reading'" @click="showReader"><t-icon name="book-open" size="16px" aria-hidden="true" />{{ labels.read }}</button>
        <button type="button" :aria-pressed="pane==='publication'" @click="showPublication"><t-icon name="file-edit" size="16px" aria-hidden="true" />{{ labels.publications }}</button>
      </div>
      <ControlledReader v-if="hasOpenedReader&&(workspace?.can_read||readerScopeUnverified)" v-show="pane==='reading'" :key="readerKey"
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
.controlled-workspace { display:flex; flex-direction:column; flex:1; min-width:0; min-height:0; overflow:auto;
  padding:var(--app-space-6) var(--app-page-pad) 0; gap:var(--app-space-4); background:var(--app-surface); color:var(--app-ink); }
.controlled-workspace > * { width:100%; max-width:var(--app-page-max); margin-inline:auto; box-sizing:border-box; }
.controlled-workspace__head { display:grid; gap:var(--app-space-2); }
.controlled-workspace__title { display:flex; align-items:center; flex-wrap:wrap; gap:var(--app-space-2) var(--app-space-4); }
.controlled-workspace h1 { flex:1 1 14rem; overflow-wrap:anywhere; margin:0; font-size:var(--app-page-title); font-weight:600; line-height:1.3; }
.controlled-workspace__back { display:inline-flex; align-items:center; gap:2px; width:fit-content; text-decoration:none;
  color:var(--library-muted, var(--td-text-color-secondary)); font-size:var(--app-text-sm); }
.controlled-workspace__back:hover { color:var(--library-ink, var(--td-text-color-primary)); }
.controlled-workspace a:focus-visible, .controlled-workspace__tabs button:focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }
.controlled-workspace__status { display:flex; align-items:center; gap:var(--app-space-2); color:var(--td-text-color-secondary); margin:0; }
.controlled-workspace__tabs { display:flex; gap:var(--app-space-5); border-bottom:1px solid var(--app-line); }
.controlled-workspace__tabs button { display:inline-flex; align-items:center; gap:var(--app-space-2); min-height:40px; padding:0 2px;
  background:none; border:0; border-bottom:2px solid transparent; margin-bottom:-1px; font:inherit; color:var(--app-ink-2); cursor:pointer; }
.controlled-workspace__tabs button:hover { color:var(--app-ink); }
.controlled-workspace__tabs button[aria-pressed="true"] { color:var(--app-ink); border-bottom-color:var(--td-brand-color); font-weight:600; }
/* The tab already names the pane; keep the heading for assistive tech only. */
.controlled-workspace__tabs ~ :deep(.controlled-queue) #controlled-queue-title,
.controlled-workspace__tabs ~ :deep(.controlled-results) > h2,
.controlled-workspace__tabs ~ :deep(.controlled-reader-shell > .controlled-results > h2) { position:absolute; width:1px; height:1px; overflow:hidden; clip:rect(0 0 0 0); white-space:nowrap; }
@media(max-width:720px) {
  .controlled-workspace { padding:var(--app-space-3) var(--app-space-3) 0; }
  .controlled-workspace h1 { flex-basis:100%; }
}
</style>
