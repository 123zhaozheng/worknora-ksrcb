<script setup lang="ts">
// The one sidebar of the bank app (contract §5/§6): brand, create, the three
// knowledge spaces, workflow entries, then one account row (profile, settings,
// administration and sign-out live in its menu). The approval count is on the bell.
import { computed, h, onBeforeUnmount, onMounted, watch } from 'vue'
import { BuildingIcon, UserIcon } from 'tdesign-icons-vue-next'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { useDeploymentCapabilitiesStore } from '@/stores/deploymentCapabilities'
import { useBankMe } from '@/api/bankSpace'
import AppTopBar from './AppTopBar.vue'
import BrandMark from '@/components/BrandMark.vue'
import UserMenu from '@/components/UserMenu.vue'
import { useLibraryActions } from './libraryActions'

const props = defineProps<{ compact: boolean }>()
const emit = defineEmits<{ navigate: [] }>()
const route = useRoute(), { t } = useI18n()
const auth = useAuthStore(), ui = useUIStore(), caps = useDeploymentCapabilitiesStore()
const bankMe = useBankMe(), me = bankMe.me
const actions = useLibraryActions()

const folded = computed(() => !props.compact && ui.sidebarCollapsed)
const canCreatePersonal = computed(() => auth.hasRole('contributor'))
const canCreateDepartment = computed(() => (me.value?.administered_departments?.length ?? 0) > 0)
const createOptions = computed(() => [
  ...(canCreatePersonal.value ? [{ content: t('bankHome.nav.createPersonal'), value: 'personal', prefixIcon: () => h(UserIcon, { size: '16px', 'aria-hidden': true }) }] : []),
  ...(canCreateDepartment.value ? [{ content: t('bankHome.nav.createDepartment'), value: 'department', prefixIcon: () => h(BuildingIcon, { size: '16px', 'aria-hidden': true }) }] : []),
])
const showConnectors = computed(() => caps.isSupported('integrations.mcpserver'))

type NavItem = { key: string; icon: string; label: string; to: Record<string, unknown>; active: boolean }
const spaceParam = computed(() => String(route.params.space || ''))
// The desktop list uses this as its single primary action. Keep the other
// permitted scope reachable through the chevron without duplicating the button.
const currentCreate = computed(() => {
  if (props.compact || folded.value || route.name !== 'spaceLibraries') return
  return createOptions.value.find(item => item.value === spaceParam.value)
})
const primary = computed<NavItem[]>(() => [
  { key: 'home', icon: 'home', label: t('bankHome.nav.home'), to: { name: 'home' }, active: route.name === 'home' },
  { key: 'personal', icon: 'user', label: t('bankHome.nav.personal'), to: { name: 'spaceLibraries', params: { space: 'personal' } }, active: route.name === 'spaceLibraries' && spaceParam.value === 'personal' },
  { key: 'department', icon: 'building', label: t('bankHome.nav.department'), to: { name: 'spaceLibraries', params: { space: 'department' } }, active: route.name === 'spaceLibraries' && spaceParam.value === 'department' },
  { key: 'plaza', icon: 'internet', label: t('bankHome.nav.plaza'), to: { name: 'plaza' }, active: route.name === 'plaza' },
])
const secondary = computed<NavItem[]>(() => [
  { key: 'approvals', icon: 'task-checked', label: t('bankHome.nav.approvals'), to: { name: 'approvals' }, active: route.name === 'approvals' },
  { key: 'groups', icon: 'usergroup', label: t('bankHome.nav.groups'), to: { name: 'userGroups' }, active: route.name === 'userGroups' },
  ...(showConnectors.value ? [{ key: 'connectors', icon: 'link', label: t('bankHome.nav.connectors'), to: { name: 'connectors' }, active: route.name === 'connectors' }] : []),
])

function onCreate(value: string) {
  if (value === 'department') actions.createDepartment()
  else actions.createPersonal()
  emit('navigate')
}

// Identity (and the bell's approval count): load once, refresh when the person changes,
// after leaving the approval centre and when the tab becomes visible again.
let last = 0
function refreshMe(force = false) {
  if (!auth.currentUserId) return
  const now = Date.now()
  if (!force && now - last < 30000) return
  last = now
  void bankMe.refresh()
}
watch(() => auth.currentUserId, (id, prev) => { if (prev && id !== prev) bankMe.clear(); refreshMe(true) }, { immediate: true })
watch(() => route.name, (name, prev) => { if (prev === 'approvals' && name !== 'approvals') refreshMe(true) })
const onVisible = () => { if (document.visibilityState === 'visible') refreshMe() }
onMounted(() => document.addEventListener('visibilitychange', onVisible))
onBeforeUnmount(() => document.removeEventListener('visibilitychange', onVisible))
</script>

<template>
  <aside class="app-sidebar" :class="{ 'app-sidebar--folded': folded, 'app-sidebar--compact': props.compact }" :aria-label="t('bankHome.nav.label')">
    <header class="app-sidebar__brand">
      <RouterLink class="brand-link" :to="{ name: 'home' }" :title="t('bankHome.brand')" :aria-label="t('bankHome.brand')" @click="emit('navigate')">
        <BrandMark />
        <span v-if="!folded" class="brand-text"><strong>{{ t('bankHome.brand') }}</strong><small>{{ t('bankHome.brandCaption') }}</small></span>
      </RouterLink>
      <AppTopBar v-if="!props.compact" :folded="folded" />
      <button v-if="!props.compact" type="button" class="icon-btn fold-btn"
        :aria-label="t(folded ? 'bankHome.nav.expand' : 'bankHome.nav.collapse')" :title="t(folded ? 'bankHome.nav.expand' : 'bankHome.nav.collapse')"
        :aria-expanded="!folded" @click="ui.toggleSidebar()">
        <t-icon :name="folded ? 'chevron-right-double' : 'chevron-left-double'" size="16px" />
      </button>
    </header>

    <div v-if="createOptions.length" class="app-sidebar__create">
      <div v-if="currentCreate" class="context-create">
        <button type="button" class="create-btn" @click="onCreate(currentCreate.value)">
          <t-icon name="add" size="16px" />
          {{ t(currentCreate.value === 'personal' ? 'bankHome.nav.newPersonal' : 'bankHome.nav.newDepartment') }}
        </button>
        <t-dropdown v-if="createOptions.length > 1" :options="createOptions" trigger="click" placement="bottom-right"
          :min-column-width="208" @click="(o: any) => onCreate(String(o.value))">
          <button type="button" class="create-btn context-create__menu" :aria-label="t('bankHome.nav.create')" aria-haspopup="menu">
            <t-icon name="chevron-down" size="14px" />
          </button>
        </t-dropdown>
      </div>
      <t-dropdown v-else :options="createOptions" trigger="click" placement="bottom-left" :min-column-width="folded ? 160 : 208" @click="(o: any) => onCreate(String(o.value))">
        <button type="button" class="create-btn app-press" :aria-label="t('bankHome.nav.create')" :title="folded ? t('bankHome.nav.create') : undefined" aria-haspopup="menu">
          <t-icon name="add" size="16px" />
          <span v-if="!folded" class="create-btn__label">{{ t('bankHome.nav.create') }}</span>
          <t-icon v-if="!folded && createOptions.length > 1" name="chevron-down" size="14px" class="create-btn__more" />
        </button>
      </t-dropdown>
    </div>

    <nav class="app-sidebar__nav">
      <RouterLink v-for="item in primary.slice(0, 1)" :key="item.key" class="nav-item" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" @click="emit('navigate')">
        <t-icon :name="item.icon" size="18px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
      <p v-if="!folded" class="nav-section">{{ t('bankHome.nav.sectionSpaces') }}</p>
      <hr v-else class="nav-divider" />
      <RouterLink v-for="item in primary.slice(1)" :key="item.key" class="nav-item" :data-space="item.key" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" @click="emit('navigate')">
        <t-icon :name="item.icon" size="18px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
      <p v-if="!folded" class="nav-section">{{ t('bankHome.nav.sectionWork') }}</p>
      <hr v-else class="nav-divider" />
      <RouterLink v-for="item in secondary" :key="item.key" class="nav-item" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" @click="emit('navigate')">
        <t-icon :name="item.icon" size="18px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
    </nav>

    <footer class="app-sidebar__foot">
      <div class="app-sidebar__account"><UserMenu :collapsed="folded" /></div>
    </footer>
  </aside>
</template>

<style scoped>
.app-sidebar{display:flex;flex-direction:column;flex:none;box-sizing:border-box;width:240px;height:100%;min-height:0;padding:var(--app-space-3) var(--app-space-3) var(--app-space-2);background:var(--app-sidebar);border-right:1px solid var(--app-line);color:var(--app-ink);overflow:hidden;transition:width var(--app-motion-base) var(--app-ease-out),padding var(--app-motion-base) var(--app-ease-out)}
.app-sidebar--folded{width:64px;padding-inline:var(--app-space-2)}
.app-sidebar__brand{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-1);min-height:40px;margin-bottom:var(--app-space-3)}
.app-sidebar--folded .app-sidebar__brand{flex-direction:column;gap:var(--app-space-1)}
.brand-link{display:flex;align-items:center;gap:var(--app-space-2);min-width:0;padding:var(--app-space-1);border-radius:var(--app-radius-md);color:var(--app-ink);text-decoration:none;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.brand-link:hover{background:var(--app-hover)}
.brand-text{display:grid;min-width:0;line-height:1.25}
.brand-text strong{font-size:var(--app-text-base);font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.brand-text small{font-size:var(--app-text-xs);color:var(--app-ink-3);white-space:nowrap}
.icon-btn{display:grid;place-items:center;flex:none;width:28px;height:28px;padding:0;border:0;border-radius:var(--app-radius-sm);background:transparent;color:var(--app-ink-3);cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out)}
.icon-btn:hover{background:var(--app-hover);color:var(--app-ink)}
.app-sidebar__create{margin-bottom:var(--app-space-4)}
.app-sidebar__create :deep(.t-dropdown){display:block}
.app-sidebar--folded .app-sidebar__create{display:flex;justify-content:center}
.create-btn{display:flex;align-items:center;gap:var(--app-space-2);width:100%;height:34px;padding:0 var(--app-space-3);border:0;border-radius:var(--app-radius-md);background:var(--app-ink);color:var(--app-surface);font:inherit;font-size:var(--app-text-base);font-weight:500;cursor:pointer;box-shadow:var(--app-elev-1);transition:background-color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.create-btn{background:var(--app-bg);color:var(--app-ink);border:1px solid var(--app-line-strong)}
.create-btn:hover{background:var(--app-hover)}
.app-sidebar--folded .create-btn{justify-content:center;width:36px;height:36px;padding:0}
.create-btn__label{flex:1;text-align:left;white-space:nowrap}
.create-btn__more{opacity:.6}
.context-create{display:flex;overflow:hidden;border-radius:var(--app-radius-md)}
.context-create .create-btn{border-radius:0}
.context-create{border:1px solid var(--app-line-strong)}
.context-create .create-btn{border:0}
.context-create .context-create__menu{width:36px;justify-content:center;padding:0;border-left:1px solid var(--app-line)}
.app-sidebar__nav{display:flex;flex-direction:column;gap:1px;flex:1;min-height:0;overflow-y:auto;overflow-x:hidden}
.nav-section{margin:var(--app-space-4) 0 var(--app-space-1);padding:0 var(--app-space-3);color:var(--app-ink-3);font-size:var(--app-text-xs);font-weight:500;letter-spacing:.02em;white-space:nowrap}
.nav-item{position:relative;display:flex;align-items:center;gap:var(--app-space-2);min-height:34px;padding:0 var(--app-space-3);box-sizing:border-box;border-radius:var(--app-radius-pill);color:var(--app-ink-2);font-size:var(--app-text-base);line-height:1.4;text-decoration:none;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out)}
.nav-item .t-icon{flex:none;color:var(--app-ink-3);transition:color var(--app-motion-fast) var(--app-ease-out)}
.nav-item:hover{background:var(--app-hover);color:var(--app-ink)}
.nav-item:hover .t-icon{color:var(--app-ink-2)}
.nav-item{border-radius:var(--app-radius-md);min-height:var(--app-nav-row-h)}
.nav-item[data-space=personal]{--active-bg:var(--app-space-personal)}
.nav-item[data-space=department]{--active-bg:var(--app-space-department)}
.nav-item[data-space=plaza]{--active-bg:var(--app-space-plaza)}
.nav-item--active,.nav-item--active:hover{background:var(--active-bg,var(--app-selected));color:var(--app-ink);font-weight:600}
.nav-item--active .t-icon,.nav-item--active:hover .t-icon{color:var(--app-ink)}
.app-sidebar--folded .nav-item{justify-content:center;padding:0}
.nav-label{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.app-sidebar:not(.app-sidebar--folded) :is(.nav-label,.nav-section,.brand-text,.create-btn__label){animation:sidebar-label-in var(--app-motion-base) var(--app-ease-out) both}
@keyframes sidebar-label-in{from{opacity:0}}
.nav-divider{width:24px;height:1px;margin:var(--app-space-2) auto;border:0;background:var(--app-line-strong)}
.app-sidebar__foot{display:flex;flex-direction:column;gap:1px;padding-top:var(--app-space-2);border-top:1px solid var(--app-line)}
.app-sidebar__account{position:relative;padding-top:2px}
.app-sidebar :is(a,button):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
.app-sidebar--compact{width:100%;height:auto;flex:1;border-right:0;padding-top:0}
.app-sidebar--compact .nav-item{min-height:44px}
.app-sidebar--compact .create-btn{height:44px}
@media (prefers-reduced-motion:reduce){.app-sidebar,.nav-item,.create-btn,.icon-btn{transition:none}.app-sidebar :is(.nav-label,.nav-section,.brand-text,.create-btn__label){animation:none}}
</style>
