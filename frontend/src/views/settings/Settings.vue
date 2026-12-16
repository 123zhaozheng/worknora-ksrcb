<template>
  <SettingsModalShell :visible="visible" :model-value="section" title="设置" :overlay-class="shellClass" manage-focus
    focus-return-fallback="button[data-guide='user-menu'], button.platform-nav-trigger" @close="shell.requestClose">
    <template #nav>
      <template v-for="(item,index) in items" :key="item.key">
        <div v-if="index===0 || items[index-1].group!==item.group" class="nav-group-title">{{ t(BANK_GROUP_LABEL[item.group]) }}</div>
        <button type="button" class="bank-nav" :data-section="item.key"
          :aria-current="section===item.key?'page':undefined" @click="requestSection(item.key)">
          <KxzIcon :name="item.icon" :active="section === item.key" size="16px"/><span class="bank-nav__label">{{ t(item.labelKey) }}</span>
        </button>
      </template>
    </template>
    <div v-if="checking" class="bank-panel" role="status">正在加载…</div>
    <div v-else class="bank-panel" @keydown="onSwitchKey" :class="{
        'bank-panel--registration': section === 'bank-registration',
        'bank-panel--models': section === 'models',
      }" :key="auth.currentUserId + ':' + auth.effectiveTenantId + ':' + section">
      <UserProfile v-if="section==='userprofile'" />
      <template v-else-if="isAdmin">
        <RegistrationSettings v-if="section==='bank-registration'" ref="editable" />
        <DepartmentSettings v-else-if="section==='bank-departments'" />
        <MemberSettings v-else-if="section==='bank-members'" />
        <GovernanceSettings v-else-if="section==='bank-governance'" />
        <ModelSettings v-else-if="section==='models'" ref="editable" />
        <RetrievalSettings v-else-if="section==='retrieval'" ref="editable" @models="requestSection('models')" />
        <ParserEngineSettings v-else-if="section==='parser'" />
        <SystemAuditLog v-else-if="section==='system-audit-log'" />
      </template>
    </div>
  </SettingsModalShell>
</template>
<script setup lang="ts">
import KxzIcon from '@/components/KxzIcon.vue'
import { computed, onUnmounted, ref, watch, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useUIStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'
import { getCurrentUser } from '@/api/auth'
import { useModalShell } from '@/composables/useModalShell'
import SettingsModalShell from '@/components/SettingsModalShell.vue'
import { BANK_GROUP_LABEL, bankSections, bankSection, type BankSettingsKey } from './bankNavigation'
import UserProfile from './UserProfile.vue'
import RegistrationSettings from './bank/RegistrationSettings.vue'
import DepartmentSettings from './bank/DepartmentSettings.vue'
import MemberSettings from './bank/MemberSettings.vue'
import GovernanceSettings from './bank/GovernanceSettings.vue'
import ModelSettings from './ModelSettings.vue'
import RetrievalSettings from './RetrievalSettings.vue'
import ParserEngineSettings from './ParserEngineSettings.vue'
import SystemAuditLog from '../system/SystemAuditLog.vue'
const route=useRoute(), router=useRouter(), ui=useUIStore(), auth=useAuthStore(), {t}=useI18n()
const visible=computed(()=>route.path==='/platform/settings'||ui.showSettingsModal)
const checked=ref(false), checking=ref(false)
const isAdmin=computed(()=>auth.isSystemAdmin && checked.value)
let epoch=0
watch([visible,()=>auth.currentUserId,()=>auth.effectiveTenantId,()=>auth.isSystemAdmin], async ([show,user,,hint])=>{
  const turn=++epoch
  checked.value=false; checking.value=false
  if (!show || !user || !hint) return
  checking.value=true
  try {
    const me=await getCurrentUser()
    if(turn===epoch) checked.value=me.success===true && me.data?.user.id===user && me.data.user.is_system_admin===true
  } catch { /* The account panel stays available when privileges cannot be confirmed. */ }
  finally { if(turn===epoch) checking.value=false }
},{immediate:true,flush:'sync'})
const local=ref<unknown>('userprofile')
const editable = ref<InstanceType<typeof RegistrationSettings> | InstanceType<typeof RetrievalSettings> | InstanceType<typeof ModelSettings>>()
const items=computed(()=>bankSections(isAdmin.value))
const section=computed(()=>bankSection(route.path==='/platform/settings'?route.query.section:local.value,isAdmin.value))
const shellClass = computed(() => {
  if (!checking.value && items.value.length === 1) return 'bank-settings-overlay bank-settings-single'
  if (!checking.value && ['userprofile', 'bank-departments', 'bank-members'].includes(section.value)) {
    return 'bank-settings-overlay bank-settings-compact'
  }
  if (section.value === 'models' || section.value === 'system-audit-log') {
    return 'bank-settings-overlay bank-settings-wide'
  }
  return 'bank-settings-overlay'
})
// The bundled TDesign switch renders a div. Forward keyboard activation
// to that same element so its existing disabled/loading checks still apply.
function onSwitchKey(event: KeyboardEvent) {
  if (event.defaultPrevented || ![' ', 'Enter'].includes(event.key)) return
  const target = event.target
  if (!(target instanceof HTMLElement) || !target.matches('.t-switch[role="switch"]')) return
  event.preventDefault()
  if (!event.repeat && target.getAttribute('aria-disabled') !== 'true') target.click()
}
function select(key:unknown) {
  // MCP 只有一个入口：旧的「连接授权」书签转到连接器。
  if(key==='integration-mcpserver'){ ui.closeSettings(); void router.replace('/platform/connectors'); return }
  local.value=bankSection(key,isAdmin.value)
  if(route.path==='/platform/settings' && !checking.value) {
    if(Object.keys(route.query).length!==1 || route.query.section!==local.value)
      void router.replace({path:route.path,query:{section:local.value as BankSettingsKey}})
  }
}
watch([()=>route.path,()=>route.query,checking,isAdmin],()=>{
  if(route.path==='/platform/settings'&&!checking.value) select(route.query.section)
},{immediate:true})
watch([()=>ui.settingsInitialSection,visible],([requested,show])=>{ if(show && requested) local.value=requested },{immediate:true})
// The modal can also open over another route. Only that mode changes section
// locally. Routed settings use the same guard for sidebar links and browser Back.
async function requestSection(key: unknown) {
  if (key === section.value) return
  if (route.path !== '/platform/settings' && editable.value && !await editable.value.confirmLeave()) return
  select(key)
}
const removeGuard = router.beforeEach((to, from) => {
  if (from.path !== '/platform/settings' || !editable.value || !to.path.startsWith('/platform/')) return
  if (to.path === from.path && to.query.section === section.value) return
  return editable.value.confirmLeave()
})
onUnmounted(removeGuard)
// UserMenu also sets the overlay flag. Do not leave it covering the previous
// page after Back, and do not clear it on an aborted navigation.
watch(() => route.path, (path, previous) => {
  if (previous === '/platform/settings' && path !== previous && ui.showSettingsModal) ui.closeSettings()
}, { flush: 'sync' })
function shortcut(event:Event) { if(visible.value) void requestSection((event as CustomEvent).detail?.section) }
onMounted(()=>window.addEventListener('settings-nav',shortcut))
onUnmounted(()=>{++epoch;window.removeEventListener('settings-nav',shortcut)})
const shell=useModalShell({visible:()=>visible.value && !editable.value?.saving,snapshot:()=>!!editable.value?.dirty,close:()=>{
  // The shell has already confirmed discard, so Back must not prompt twice.
  editable.value?.reset()
  ui.closeSettings()
  if(route.path==='/platform/settings'){
    const back=router.options.history.state.back
    if(typeof back==='string'&&back.startsWith('/platform/')&&!back.startsWith('/platform/settings')) router.back()
    else void router.replace('/platform/knowledge-bases')
  }
}})
</script>
<style scoped>
.bank-nav{display:flex;gap:var(--app-space-2);align-items:center;width:100%;min-height:32px;margin-bottom:1px;border:0;border-radius:var(--app-radius-pill);padding:0 var(--app-space-3);text-align:left;cursor:pointer;font:inherit;font-size:var(--app-text-base);color:var(--app-ink-2);background:transparent;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out)}
.bank-nav .t-icon{flex:none;color:var(--app-ink-3);transition:color var(--app-motion-fast) var(--app-ease-out)}
.bank-nav__label{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.bank-nav:hover{background:var(--app-hover);color:var(--app-ink)}
.bank-nav:hover .t-icon{color:var(--app-ink-2)}
.bank-nav{border-radius:var(--app-radius-md)}
.bank-nav[aria-current]{background:var(--app-selected);color:var(--app-ink);font-weight:600}
.bank-nav[aria-current] .t-icon{color:var(--app-ink)}
.bank-nav:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:-2px}
.bank-panel{box-sizing:border-box;width:100%;max-width:calc(var(--app-settings-max) + 2 * var(--app-space-10));padding:var(--app-space-6) var(--app-space-10) var(--app-space-10);min-width:0}
.bank-panel[role="status"]{color:var(--app-ink-2)}
.bank-panel>section>:deep(h2),.bank-panel>section>h2{margin:0 0 var(--app-space-1);font-size:var(--app-page-title);font-weight:600;line-height:1.3;color:var(--app-ink)}
.bank-panel>section>p{margin:0 0 var(--app-space-6);color:var(--app-ink-2);line-height:22px}
@media (max-width:720px){.bank-panel{padding:var(--app-space-5) var(--app-space-4) var(--app-space-8)}.bank-nav{flex:none;width:auto;min-height:44px;white-space:nowrap;margin-bottom:0}}

.bank-nav {
  min-height: 36px;
  border: 1px solid transparent;
  margin-bottom: 2px;
  color: var(--app-ink-2);
  transition: none;
}
.bank-nav .t-icon { color: var(--app-ink-2); transition: none; }
.bank-nav[aria-current] {
  background: var(--app-surface);
  border-color: var(--app-line);
  font-weight: 500;
}
.bank-nav:focus-visible { outline-color: var(--app-focus-border); }
.bank-panel :deep(.t-switch[role="switch"]:focus-visible) {
  outline: 2px solid var(--app-focus-border);
  outline-offset: 2px;
}
.bank-panel {
  max-width: 840px;
  padding: var(--app-space-6) 56px var(--app-space-6) var(--app-space-6);
}
.bank-settings-wide .bank-panel { max-width: none; }
.bank-panel--registration {
  flex: 1;
  min-height: 0;
  padding-bottom: 0;
}
@media (min-width: 1060px) and (min-height: 690px) {
  .bank-panel--models {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
}
@media (max-width: 720px) {
  .bank-panel { padding: 20px 16px 24px; }
  .bank-nav { width: 100%; min-height: 44px; padding-inline: 8px; }
  .bank-panel--registration { padding-bottom: 0; }
  .bank-settings-single .bank-panel { padding-top: var(--app-space-4); }
}
</style>
