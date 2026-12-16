<script setup lang="ts">
// The one sidebar of the bank app (contract §5/§6): brand, create, the three
// knowledge spaces, workflow entries, then one account row (profile, settings,
// administration and sign-out live in its menu). The approval count is on the bell.
import { computed, h, onBeforeUnmount, onMounted, watch } from 'vue'
import KxzIcon from '@/components/KxzIcon.vue'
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
  ...(canCreatePersonal.value ? [{ content: t('bankHome.nav.createPersonal'), value: 'personal', prefixIcon: () => h(KxzIcon, { name: 'library', size: '16px' }) }] : []),
  ...(canCreateDepartment.value ? [{ content: t('bankHome.nav.createDepartment'), value: 'department', prefixIcon: () => h(KxzIcon, { name: 'building', size: '16px' }) }] : []),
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
  { key: 'personal', icon: 'library', label: t('bankHome.nav.personal'), to: { name: 'spaceLibraries', params: { space: 'personal' } }, active: route.name === 'spaceLibraries' && spaceParam.value === 'personal' },
  { key: 'department', icon: 'building', label: t('bankHome.nav.department'), to: { name: 'spaceLibraries', params: { space: 'department' } }, active: route.name === 'spaceLibraries' && spaceParam.value === 'department' },
  { key: 'plaza', icon: 'plaza', label: t('bankHome.nav.plaza'), to: { name: 'plaza' }, active: route.name === 'plaza' },
])
const secondary = computed<NavItem[]>(() => [
  { key: 'approvals', icon: 'approval', label: t('bankHome.nav.approvals'), to: { name: 'approvals' }, active: route.name === 'approvals' },
  { key: 'groups', icon: 'users', label: t('bankHome.nav.groups'), to: { name: 'userGroups' }, active: route.name === 'userGroups' },
  ...(showConnectors.value ? [{ key: 'connectors', icon: 'connector', label: t('bankHome.nav.connectors'), to: { name: 'connectors' }, active: route.name === 'connectors' }] : []),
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
      <RouterLink class="brand-link" :to="{ name: 'home' }" :title="`${t('bankHome.brand')} · ${t('bankHome.brandCaption')}`" :aria-label="`${t('bankHome.brand')} · ${t('bankHome.brandCaption')}`" @click="emit('navigate')">
        <BrandMark />
        <span v-if="!folded" class="brand-text"><strong>{{ t('bankHome.brand') }}</strong><small>{{ t('bankHome.brandCaption') }}</small></span>
      </RouterLink>
      <AppTopBar v-if="!props.compact" :folded="folded" />
      <button v-if="!props.compact" type="button" class="icon-btn fold-btn"
        :aria-label="t(folded ? 'bankHome.nav.expand' : 'bankHome.nav.collapse')" :title="t(folded ? 'bankHome.nav.expand' : 'bankHome.nav.collapse')"
        :aria-expanded="!folded" @click="ui.toggleSidebar()">
        <KxzIcon :name="folded ? 'chevron-right-double' : 'chevron-left-double'" size="16px" />
      </button>
    </header>

    <div v-if="createOptions.length" class="app-sidebar__create">
      <div v-if="currentCreate" class="context-create">
        <button type="button" class="create-btn" @click="onCreate(currentCreate.value)">
          <KxzIcon name="plus" size="16px" />
          {{ t(currentCreate.value === 'personal' ? 'bankHome.nav.newPersonal' : 'bankHome.nav.newDepartment') }}
        </button>
        <t-dropdown v-if="createOptions.length > 1" :options="createOptions" trigger="click" placement="bottom-right"
          :min-column-width="208" @click="(o: any) => onCreate(String(o.value))">
          <button type="button" class="create-btn context-create__menu" :aria-label="t('bankHome.nav.create')" aria-haspopup="menu">
            <KxzIcon name="chevron-down" size="14px" />
          </button>
        </t-dropdown>
      </div>
      <t-dropdown v-else :options="createOptions" trigger="click" placement="bottom-left" :min-column-width="folded ? 160 : 208" @click="(o: any) => onCreate(String(o.value))">
        <button type="button" class="create-btn" :aria-label="t('bankHome.nav.create')" :title="folded ? t('bankHome.nav.create') : undefined" aria-haspopup="menu">
          <KxzIcon name="plus" size="16px" />
          <span v-if="!folded" class="create-btn__label">{{ t('bankHome.nav.create') }}</span>
          <KxzIcon v-if="!folded && createOptions.length > 1" name="chevron-down" size="14px" class="create-btn__more" />
        </button>
      </t-dropdown>
    </div>

    <nav class="app-sidebar__nav">
      <RouterLink v-for="item in primary.slice(0, 1)" :key="item.key" class="nav-item" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" :aria-label="folded ? item.label : undefined" @click="emit('navigate')">
        <KxzIcon :name="item.icon" :active="item.active" size="20px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
      <p v-if="!folded" class="nav-section">{{ t('bankHome.nav.sectionSpaces') }}</p>
      <hr v-else class="nav-divider" />
      <RouterLink v-for="item in primary.slice(1)" :key="item.key" class="nav-item" :data-space="item.key" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" :aria-label="folded ? item.label : undefined" @click="emit('navigate')">
        <KxzIcon :name="item.icon" :active="item.active" size="20px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
      <p v-if="!folded" class="nav-section">{{ t('bankHome.nav.sectionWork') }}</p>
      <hr v-else class="nav-divider" />
      <RouterLink v-for="item in secondary" :key="item.key" class="nav-item" :class="{ 'nav-item--active': item.active }"
        :to="item.to" :aria-current="item.active ? 'page' : undefined" :title="folded ? item.label : undefined" :aria-label="folded ? item.label : undefined" @click="emit('navigate')">
        <KxzIcon :name="item.icon" :active="item.active" size="20px" /><span v-if="!folded" class="nav-label">{{ item.label }}</span>
      </RouterLink>
    </nav>

    <footer class="app-sidebar__foot">
      <div class="app-sidebar__account"><UserMenu :collapsed="folded" /></div>
    </footer>
  </aside>
</template>

<style scoped>
.app-sidebar {
  display: flex;
  flex-direction: column;
  flex: none;
  box-sizing: border-box;
  width: 248px;
  height: 100%;
  min-height: 0;
  padding: var(--app-space-3) var(--app-space-3) var(--app-space-2);
  border-inline-end: 1px solid var(--app-line);
  background: var(--app-sidebar);
  color: var(--app-ink);
  /* The nav owns its scroll. The account popover must be able to open from a collapsed rail. */
}
.app-sidebar--folded { width: 64px; padding-inline: var(--app-space-2); }
.app-sidebar__brand {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-1);
  min-height: 40px;
  margin-block-end: var(--app-space-3);
}
.app-sidebar--folded .app-sidebar__brand { flex-direction: column; flex: none; }
.app-sidebar__brand .topbar { gap: var(--app-space-1); }
.brand-link {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
  padding: var(--app-space-1);
  border-radius: var(--app-radius-md);
  color: var(--app-ink);
  text-decoration: none;
}
.brand-link:hover { background: var(--app-hover); }
.brand-text { display: grid; grid-template-columns: minmax(0, 1fr); min-width: 0; line-height: 1.35; }
.brand-text strong, .brand-text small { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.brand-text strong { font-size: var(--app-text-base); font-weight: 600; }
.brand-text small { color: var(--app-ink-2); font-size: var(--app-text-xs); }
.icon-btn {
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--app-ink-2);
  cursor: pointer;
}
.icon-btn:hover { background: var(--app-hover); color: var(--app-ink); }
.app-sidebar__create { margin-block-end: var(--app-space-3); }
.app-sidebar__create :deep(.t-dropdown) { display: block; }
.app-sidebar--folded .app-sidebar__create { display: flex; justify-content: center; }
.create-btn {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  width: 100%;
  min-height: 32px;
  box-sizing: border-box;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink);
  font: 500 var(--app-text-base)/1.4 var(--app-font-family);
  text-align: start;
  cursor: pointer;
}
.create-btn:hover { background: var(--app-hover); }
.create-btn .t-icon { flex: none; }
.app-sidebar--folded .create-btn { justify-content: center; width: 32px; padding: 0; }
.create-btn__label { flex: 1; min-width: 0; white-space: nowrap; }
.create-btn__more { color: var(--app-ink-2); }
.context-create {
  display: flex;
  overflow: hidden;
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
}
.context-create .create-btn { border: 0; border-radius: 0; }
.context-create .context-create__menu {
  justify-content: center;
  width: 32px;
  padding: 0;
  border-inline-start: 1px solid var(--app-line);
}
.app-sidebar__nav {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 1px;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
}
.nav-section {
  margin: var(--app-space-4) 0 var(--app-space-1);
  padding-inline: var(--app-space-2);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  white-space: nowrap;
}
.nav-item {
  display: flex;
  align-items: center;
  flex: none;
  gap: var(--app-space-2);
  min-height: 36px;
  box-sizing: border-box;
  padding-inline: var(--app-space-2);
  border: 1px solid transparent;
  border-radius: var(--app-radius-md);
  color: var(--app-ink-2);
  font-size: var(--app-text-base);
  line-height: 1.4;
  text-decoration: none;
  transition: background-color var(--app-motion-fast) var(--app-ease-out);
}
.nav-item .t-icon { flex: none; }
.nav-item:hover { background: var(--app-hover); color: var(--app-ink); }
.nav-item--active, .nav-item--active:hover {
  border-color: var(--app-line);
  background: var(--app-surface);
  color: var(--app-ink);
  font-weight: 600;
}
.app-sidebar--folded .nav-item { justify-content: center; padding: 0; }
.nav-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nav-divider {
  flex: none;
  width: 24px;
  height: 1px;
  margin: var(--app-space-2) auto;
  border: 0;
  background: var(--app-line-strong);
}
.app-sidebar__foot { padding-top: var(--app-space-2); border-top: 1px solid var(--app-line); }
.app-sidebar__account { position: relative; }
.app-sidebar :is(a, button):focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: -2px; }
.app-sidebar__brand :is(.brand-link, .fold-btn):focus-visible { outline-color: var(--app-ink); outline-offset: 2px; }
.app-sidebar--compact { width: 100%; height: auto; flex: 1; border-inline-end: 0; padding-top: 0; }
.app-sidebar--compact .nav-item, .app-sidebar--compact .create-btn { min-height: 44px; }
@media (prefers-reduced-motion: reduce) { .nav-item { transition: none; } }
</style>
