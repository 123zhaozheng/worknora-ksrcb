<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { approvedDepartment } from './bankAffiliation'
import { controlledHttpStatus, getControlledIdentity, getControlledWorkspaces, getControlledWorkspacesAcross, getBankReadingCatalog,
  type ControlledIdentity, type ControlledWorkspace } from '@/api/bankControlled'
import { getDepartmentLibraries, type DepartmentLibraries } from '@/api/bankDepartment'
import { useDepartmentLabels } from './labels'
import DepartmentManagement from './DepartmentManagement.vue'

const auth = useAuthStore(), route = useRoute(), router = useRouter(), labels = useDepartmentLabels()
const identity = shallowRef<ControlledIdentity>(), managed = shallowRef<DepartmentLibraries>()
const workspaces = shallowRef<ControlledWorkspace[]>([]), query = ref('')
const state = ref<'loading'|'ready'|'failed'|'denied'>('loading'), notice = ref('')
const affiliation = shallowRef<{id:string;name?:string}>(), published = shallowRef<{kb_id:string;title:string}[]>([])
const canManage = computed(() => identity.value?.department_administrator === true)
const tab = computed(() => canManage.value && route.query.view !== 'access' ? 'admin' : 'access')
const currentDepartment = computed(() => identity.value?.department ?? affiliation.value)
const matches = (name: string) => name.toLocaleLowerCase().includes(query.value.trim().toLocaleLowerCase())
const groups = computed(() => {
  const groups: {name:string; rows:ControlledWorkspace[]}[] = [
    {name:labels.value.local, rows:[]}, {name:labels.value.cross, rows:[]}, {name:labels.value.other, rows:[]},
  ]
  for (const kb of workspaces.value) {
    if (!matches(kb.name)) continue
    if (kb.department?.id === currentDepartment.value?.id && kb.department) groups[0].rows.push(kb)
    else if (kb.cross_department) groups[1].rows.push(kb)
    else groups[2].rows.push(kb)
  }
  return groups.filter(group => group.rows.length)
})
let lastUser = '', lastTenant = ''
let call: AbortController | undefined
// Department libraries a colleague administers live in that colleague's
// workspace; list them from every other workspace this user belongs to.
async function otherWorkspaceLibraries(tenant: number | string, signal: AbortSignal) {
  const others = (auth.memberships ?? []).map(m => m.tenant_id).filter(id => String(id) !== String(tenant))
  return others.length ? getControlledWorkspacesAcross(others, signal) : []
}
async function refresh(message = '') {
  call?.abort()
  const request = call = new AbortController()
  const user = auth.currentUserId, tenant = auth.effectiveTenantId
  if (user !== lastUser || String(tenant) !== lastTenant) identity.value = undefined
  lastUser = user; lastTenant = String(tenant)
  managed.value = undefined; workspaces.value = [];affiliation.value=undefined;published.value=[]; state.value = 'loading'; notice.value = message
  if (!user || !tenant) { state.value = 'denied'; return }
  try {
    let receipt:ControlledIdentity|undefined
    try { receipt=await getControlledIdentity(request.signal) }
    catch(e){ if(![403,404].includes(controlledHttpStatus(e)??0))throw e }
    if (request.signal.aborted) return
    if(receipt && String(tenant)!==String(receipt.tenant_id)){identity.value=undefined;state.value='denied';return}
    if(!receipt?.employee||!receipt.department){
      identity.value=undefined
      const approved=await approvedDepartment(user,tenant)
      if(request.signal.aborted)return
      if(!approved){state.value='denied';return}
      const [rows,shared]=await Promise.all([getBankReadingCatalog(request.signal),otherWorkspaceLibraries(tenant,request.signal)])
      if(request.signal.aborted)return
      affiliation.value=approved;published.value=rows;workspaces.value=shared;state.value='ready';return
    }
    identity.value = receipt
    if (tab.value === 'admin') {
      const listing = await getDepartmentLibraries(request.signal)
      if (request.signal.aborted) return
      if (listing.department.id !== receipt.department.id) { state.value='denied'; identity.value=undefined; return }
      managed.value = listing
    } else {
      const [rows, shared] = await Promise.all([getControlledWorkspaces(request.signal), otherWorkspaceLibraries(tenant, request.signal)])
      if (request.signal.aborted) return
      workspaces.value = [...rows, ...shared.filter(s => !rows.some(r => r.kb_id === s.kb_id))]
    }
    state.value = 'ready'
  } catch (err) {
    if (request.signal.aborted) return
    const status = controlledHttpStatus(err)
    state.value = status === 401 || status === 403 || status === 404 ? 'denied' : 'failed'
    if (state.value === 'denied') identity.value = undefined
  }
}
async function switchTab(target:'admin'|'access', focus = false) {
  await router.replace({ name:'departmentWorkspace', query: target === 'access' ? {view:'access'} : {} })
  if (focus) await nextTick(() => document.getElementById('dept-tab-' + target)?.focus())
}
function tabKey(e:KeyboardEvent) {
  const target = e.key === 'Home' ? 'admin' : e.key === 'End' ? 'access'
    : ['ArrowLeft','ArrowRight'].includes(e.key) ? (tab.value === 'admin' ? 'access' : 'admin') : undefined
  if (target) { e.preventDefault(); void switchTab(target,true) }
}
watch([() => auth.currentUserId, () => auth.effectiveTenantId, () => route.query.view], () => {
  query.value = ''; void refresh()
}, {immediate:true,flush:'sync'})
onBeforeUnmount(() => call?.abort())
</script>
<template>
  <main class="department-page" data-testid="dept-page">
    <header class="department-heading">
      <div class="dept-glyph" aria-hidden="true"><t-icon name="root-list" size="26px" /></div>
      <div><p>{{ labels.workspace }}</p><h1>{{ currentDepartment?.name || currentDepartment?.id || labels.manage }}</h1></div>
      <span v-if="identity" class="department-role"><t-icon :name="canManage ? 'user-setting' : 'user'" size="14px" aria-hidden="true" />{{ canManage ? labels.admin : labels.employee }}</span>
    </header>
    <div v-if="canManage" class="department-tabs" role="tablist" :aria-label="labels.workspace" @keydown="tabKey">
      <button v-for="item in (['admin','access'] as const)" :id="'dept-tab-'+item" :key="item"
        :data-testid="'dept-'+item+'-tab'" type="button" role="tab" :aria-selected="tab===item"
        :tabindex="tab===item?0:-1" aria-controls="dept-content" @click="switchTab(item)">
        <t-icon :name="item==='admin' ? 'usergroup' : 'lock-on'" size="16px" aria-hidden="true" />{{ item==='admin' ? labels.manage : labels.access }}
      </button>
    </div>
    <section id="dept-content" :role="canManage?'tabpanel':undefined" :aria-labelledby="canManage?'dept-tab-'+tab:undefined"
      :aria-busy="state==='loading'" class="dept-content">
      <p v-if="notice" role="status" class="status-line">{{ notice }}</p>
      <div v-if="state==='loading'" class="empty" role="status"><t-loading size="20px" /><p>{{ labels.loading }}</p></div>
      <div v-else-if="state!=='ready'" class="empty" role="status">
        <t-icon name="lock-on" size="24px"/><p>{{ state==='denied' ? labels.denied : labels.unavailable }}</p>
        <button type="button" data-testid="dept-retry" class="action" @click="refresh()"><t-icon name="refresh" size="16px" aria-hidden="true" />{{ labels.retry }}</button>
      </div>
      <template v-else>
        <div class="department-tools">
          <h2 :class="{ 'sr-only': canManage }">{{ tab==='admin' ? labels.manage : labels.access }}</h2>
          <label class="filter"><t-icon name="search" size="16px"/><input v-model="query" type="search" data-testid="dept-search"
            :aria-label="labels.search" :placeholder="labels.search"></label>
        </div>
        <DepartmentManagement v-if="tab==='admin' && managed" :catalog="managed" :query="query" :self="auth.currentUserId || ''"
          @refresh="refresh" />
        <section v-else-if="affiliation" aria-label="授权给我" class="grant-group">
          <h3>授权给我</h3>
          <RouterLink v-for="kb in published.filter(row=>matches(row.title))" :key="kb.kb_id" class="grant-row" :to="{name:'grantedLibraryReader',params:{kbId:kb.kb_id},query:{from:'department'}}">
            <span class="book-glyph"><t-icon name="book" size="19px"/></span><strong class="grant-copy">{{kb.title}}</strong><t-icon name="chevron-right" size="16px"/>
          </RouterLink>
          <div v-if="!published.some(row=>matches(row.title))" class="empty"><t-icon :name="query.trim()?'search':'folder-open'" size="28px" /><p>{{query.trim()?labels.noMatch:labels.noAccess}}</p></div>
        </section>
        <div v-else-if="!groups.length" class="empty" role="status">
          <t-icon name="folder-open" size="28px" /><p>{{ query.trim() ? labels.noMatch : labels.noAccess }}</p>
        </div>
        <section v-for="group in tab==='access'?groups:[]" :key="group.name" class="grant-group">
          <h3>{{ group.name }} <small>{{ group.rows.length }}</small></h3>
          <RouterLink v-for="kb in group.rows" :key="kb.kb_id" class="grant-row" data-testid="dept-open"
            :to="{name:'controlledKnowledgeWorkspace',params:{kbId:kb.kb_id},query:{from:'department'}}">
            <span class="book-glyph"><t-icon name="book" size="19px" /></span>
            <span class="grant-copy"><strong>{{ kb.name }}</strong><small v-if="kb.department">{{ kb.department.name || kb.department.id }}</small></span>
            <span class="grant-right">
              <t-icon v-if="kb.can_read" name="browse" size="16px" role="img" :aria-label="labels.canRead" :title="labels.canRead" />
              <t-icon v-if="kb.can_author" name="edit" size="16px" role="img" :aria-label="labels.canAuthor" :title="labels.canAuthor" />
              <t-icon v-if="kb.can_review" name="check-rectangle" size="16px" role="img" :aria-label="labels.canReview" :title="labels.canReview" />
            </span>
            <t-icon name="chevron-right" size="16px"/>
          </RouterLink>
        </section>
      </template>
    </section>
  </main>
</template>
<style src="./department.css"></style>
