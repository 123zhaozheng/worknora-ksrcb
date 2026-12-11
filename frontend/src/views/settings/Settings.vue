<template>
  <SettingsModalShell :visible="visible" title="设置" @close="shell.requestClose">
    <template #nav>
      <template v-for="(item,index) in items" :key="item.key">
        <div v-if="index===0" class="nav-group-title">个人</div>
        <div v-else-if="index===1" class="nav-group-title">系统管理</div>
        <button type="button" class="bank-nav"
          :aria-current="section===item.key?'page':undefined" @click="select(item.key)">
          <t-icon :name="item.icon" size="16px"/>{{ item.label }}
        </button>
      </template>
    </template>
    <div v-if="checking" class="bank-panel" role="status">正在加载…</div>
    <div v-else class="bank-panel" :key="auth.currentUserId + ':' + auth.effectiveTenantId">
      <UserProfile v-if="section==='userprofile'" />
      <template v-else-if="isAdmin">
        <BankDirectory v-if="section==='bank-departments'" />
        <ModelSettings v-else-if="section==='models'" />
        <ParserEngineSettings v-else-if="section==='parser'" />
        <section v-else-if="section==='integration-mcpserver'"><h2>原生工具端点</h2><p>部署包含受管知识库时，原生端点停用。个人知识库授权请到左侧「连接器」。</p><McpServerIntegrationSettings /></section>
        <SystemAuditLog v-else-if="section==='system-audit-log'" />
      </template>
    </div>
  </SettingsModalShell>
</template>
<script setup lang="ts">
import { computed, onUnmounted, ref, watch, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useUIStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'
import { getCurrentUser } from '@/api/auth'
import { useModalShell } from '@/composables/useModalShell'
import SettingsModalShell from '@/components/SettingsModalShell.vue'
import { bankSections, bankSection, type BankSettingsKey } from './bankNavigation'
import UserProfile from './UserProfile.vue'
import BankDirectory from './BankDirectory.vue'
import ModelSettings from './ModelSettings.vue'
import ParserEngineSettings from './ParserEngineSettings.vue'
import SystemAuditLog from '../system/SystemAuditLog.vue'
import McpServerIntegrationSettings from '../integrations/McpServerIntegrationSettings.vue'
const route=useRoute(), router=useRouter(), ui=useUIStore(), auth=useAuthStore()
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
const items=computed(()=>bankSections(isAdmin.value))
const section=computed(()=>bankSection(route.path==='/platform/settings'?route.query.section:local.value,isAdmin.value))
function select(key:unknown) {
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
function shortcut(event:Event) { if(visible.value) select((event as CustomEvent).detail?.section) }
onMounted(()=>window.addEventListener('settings-nav',shortcut))
onUnmounted(()=>{++epoch;window.removeEventListener('settings-nav',shortcut)})
const shell=useModalShell({visible:()=>visible.value,close:()=>{
  ui.closeSettings()
  if(route.path==='/platform/settings'){
    const back=router.options.history.state.back
    if(typeof back==='string'&&back.startsWith('/platform/')&&!back.startsWith('/platform/settings')) router.back()
    else void router.replace('/platform/knowledge-bases')
  }
}})
</script>
<style scoped>
.bank-nav{display:flex;gap:var(--app-space-2);align-items:center;width:100%;min-height:var(--app-nav-row-h);margin-bottom:2px;border:0;border-radius:var(--app-radius-sm);padding:0 var(--app-space-3);text-align:left;cursor:pointer;font:inherit;color:var(--app-ink);background:transparent;transition:background-color var(--app-motion-fast) ease,color var(--app-motion-fast) ease}
.bank-nav .t-icon{color:var(--app-ink-2)}
.bank-nav:hover{background:var(--app-hover)}
.bank-nav[aria-current]{background:var(--app-selected);color:var(--app-on-selected);font-weight:600}
.bank-nav[aria-current] .t-icon{color:inherit}
.bank-nav:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:-2px}
.bank-panel{box-sizing:border-box;width:100%;max-width:calc(var(--app-settings-max) + 2 * var(--app-space-10));padding:var(--app-space-6) var(--app-space-10) var(--app-space-10);min-width:0}
.bank-panel[role="status"]{color:var(--app-ink-2)}
.bank-panel>section>:deep(h2),.bank-panel>section>h2{margin:0 0 var(--app-space-1);font-size:var(--app-page-title);font-weight:600;line-height:1.3;color:var(--app-ink)}
.bank-panel>section>p{margin:0 0 var(--app-space-6);color:var(--app-ink-2);line-height:22px}
@media (max-width:720px){.bank-panel{padding:var(--app-space-5) var(--app-space-4) var(--app-space-8)}.bank-nav{flex:none;width:auto;white-space:nowrap;margin-bottom:0}}
</style>
