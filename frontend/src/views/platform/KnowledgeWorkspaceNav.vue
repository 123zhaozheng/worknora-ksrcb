<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useUIStore } from '@/stores/ui'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useOrganizationStore } from '@/stores/organization'
import { useResourcePins } from '@/composables/useResourcePins'
import UserMenu from '@/components/UserMenu.vue'
import DepartmentNavLink from '../department/DepartmentNavLink.vue'

const pins = useResourcePins()
const props = defineProps<{compact: boolean}>()
const emit = defineEmits<{navigate: []}>()
const route = useRoute(), {t} = useI18n()
const auth = useAuthStore(), ui = useUIStore(), resources = useChatResourcesStore(), orgs = useOrganizationStore()
const folded = ref(false), filterOpen = ref(false), filter = ref(''), field = ref<HTMLInputElement>(), searchTrigger = ref<HTMLButtonElement>()
const hiddenGroups = ref(new Set<string>())
const ready = ref(false), failed = ref(false)
const showShelf = computed(() => props.compact || !folded.value)
const onConnectors = computed(() => route.name === 'connectors')
const activeScope = computed(() => String(route.query.scope || 'all'))
const links = computed(() => [
  { scope:'all', icon:'folder-open', label:t('libraryFrame.all') },
  { scope:'mine', icon:'layers', label:t('libraryFrame.personal') },
  { scope:'granted', icon:'usergroup', label:t('libraryFrame.granted') },
  { scope:'favorites', icon:'star', label:t('listSpaceSidebar.favorites') },
  { scope:'recents', icon:'history', label:t('listSpaceSidebar.recents') },
])
// Cache invalidation on identity changes belongs to the native stores. Keep
// the previous identity's names offscreen while the replacement list loads.
let revision = 0
async function refresh() {
  const request = ++revision
  ready.value = false
  failed.value = false
  if (!auth.currentUserId || !auth.effectiveTenantId) return
  try {
    await resources.ensureKnowledgeBases()
    if (request === revision) ready.value = true
  } catch {
    if (request === revision) failed.value = true
  }
}
watch([() => auth.currentUserId, () => auth.effectiveTenantId], () => {
  filter.value = ''; hiddenGroups.value = new Set(); void refresh()
}, { immediate:true, flush:'sync' })
type ShelfItem = { id: string; name: string; type?: string; creator_id?: string }
const groups = computed(() => {
  const mine: ShelfItem[] = [], workspace: ShelfItem[] = [], shared: ShelfItem[] = []
  const seen = new Set<string>(), term = filter.value.trim().toLocaleLowerCase()
  function add(target: ShelfItem[], item?: ShelfItem) {
    if (!item?.id || !item.name || seen.has(item.id) || !item.name.toLocaleLowerCase().includes(term)) return
    seen.add(item.id); target.push(item)
  }
  if (ready.value) {
    // Reader visibility is an ACL decision, not model readiness. Unconfigured
    // libraries can still contain readable files and belong on this shelf.
    for (const kb of resources.rawKnowledgeBases) add(kb.creator_id === auth.currentUserId ? mine : workspace, kb)
    for (const share of orgs.sharedKnowledgeBases) add(shared, share.knowledge_base)
  }
  return [
    {id:'mine', label:t('knowledgeList.sections.mine'), rows:mine},
    {id:'workspace', label:t('libraryFrame.available'), rows:workspace},
    {id:'shared', label:t('libraryFrame.granted'), rows:shared},
  ].filter(group => group.rows.length)
})
function toggleGroup(id: string) {
  const copy = new Set(hiddenGroups.value)
  if (copy.has(id)) copy.delete(id); else copy.add(id)
  hiddenGroups.value = copy
}
function toggleFilter() {
  filterOpen.value = !filterOpen.value
  if (filterOpen.value) nextTick(() => field.value?.focus())
  else { filter.value=''; nextTick(() => searchTrigger.value?.focus()) }
}
</script>
<template>
  <div class="library-navigation">
    <nav class="library-rail" :aria-label="t('libraryFrame.nav')">
      <RouterLink class="rail-brand" :to="{ name:'knowledgeBaseList' }" :aria-label="t('libraryFrame.home')" @click="emit('navigate')">
        <svg width="29" height="29" viewBox="0 0 32 32" aria-hidden="true" fill="none"><path d="M5 5.8c3.9-.6 7.6 0 11 2.4v19c-2.9-2-6.4-2.7-11-2.2V5.8Z" fill="currentColor"/><path d="M18.7 8c2.5-1.6 5.2-2.5 8.3-2.7V24c-3.5.4-6.1 1.3-8.3 2.8V8Z" fill="currentColor" opacity=".67"/><path d="M8.8 11.3c1.3.1 2.7.5 3.9 1.1" stroke="var(--library-paper)" stroke-width="1.5" stroke-linecap="round"/></svg>
      </RouterLink>
      <RouterLink class="rail-item" :class="{current:!onConnectors && route.name !== 'settings'}" :to="{name:'knowledgeBaseList'}" @click="emit('navigate')">
        <t-icon name="book-open" size="21px" /><span>{{ t('menu.knowledgeBase') }}</span>
      </RouterLink>
      <RouterLink class="rail-item" :class="{current:onConnectors}" to="/platform/connectors" @click="emit('navigate')">
        <t-icon name="link" size="21px" /><span>{{ t('libraryFrame.connectors') }}</span>
      </RouterLink>
      <div class="rail-foot">
        <button v-if="!props.compact" type="button" class="rail-item rail-icon" :aria-label="t(folded ? 'menu.expandSidebar' : 'menu.collapseSidebar')" :title="t(folded ? 'menu.expandSidebar' : 'menu.collapseSidebar')" :aria-expanded="showShelf" aria-controls="library-shelf" @click="folded=!folded"><t-icon :name="folded?'chevron-right':'chevron-left'" size="18px" /></button>
        <RouterLink class="rail-item" :class="{current:route.name === 'settings'}" :to="{path:'/platform/settings',query:{section:'userprofile'}}" @click="ui.openSettings('userprofile'); emit('navigate')">
          <t-icon name="setting" size="20px" /><span>{{ t('general.settings') }}</span>
        </RouterLink>
      </div>
    </nav>
    <aside v-show="showShelf" id="library-shelf" class="library-shelf" :aria-label="t('libraryFrame.home')">
      <header class="shelf-heading">
        <h2>{{ t('libraryFrame.home') }}</h2>
        <button ref="searchTrigger" type="button" :aria-label="t('libraryFrame.find')" :title="t('libraryFrame.find')" :aria-expanded="filterOpen" class="shelf-search" @click="toggleFilter"><t-icon :name="filterOpen?'close':'search'" size="18px" /></button>
      </header>
      <div v-if="filterOpen" class="shelf-input"><input ref="field" v-model="filter" type="search" :aria-label="t('libraryFrame.find')" :placeholder="t('libraryFrame.find')" @keydown.esc.prevent.stop="toggleFilter"></div>
      <div class="shelf-scroll">
        <nav v-if="!filter.trim()" class="shelf-shortcuts" :aria-label="t('libraryFrame.all')">
          <RouterLink v-for="item in links" :key="item.scope" class="shelf-link" :class="{selected:route.name==='knowledgeBaseList' && activeScope===item.scope}" :to="{name:'knowledgeBaseList',query:{scope:item.scope}}" @click="emit('navigate')">
            <t-icon :name="item.icon" size="16px" /><span>{{ item.label }}</span>
          </RouterLink>
        </nav>
        <DepartmentNavLink v-show="!filter.trim()" @navigate="emit('navigate')" />
        <section v-for="group in groups" :key="group.id" class="shelf-group">
          <button type="button" class="shelf-group-toggle" :aria-expanded="!hiddenGroups.has(group.id) || !!filter.trim()" @click="toggleGroup(group.id)">
            <span>{{ group.label }}</span><t-icon :name="hiddenGroups.has(group.id)&&!filter.trim()?'chevron-right':'chevron-down'" size="14px"/>
          </button>
          <ul v-if="!hiddenGroups.has(group.id) || filter.trim()"><li v-for="kb in group.rows" :key="kb.id">
            <RouterLink class="shelf-link shelf-book" :class="{selected:route.name==='knowledgeBaseDetail' && route.params.kbId===kb.id}" :to="{name:'knowledgeBaseDetail',params:{kbId:kb.id}}" :title="kb.name" @click="pins.touchRecent('kb',kb.id); emit('navigate')">
              <t-icon :name="kb.type==='faq'?'chat-bubble-help':'book'" size="16px" /><span>{{ kb.name }}</span>
            </RouterLink>
          </li></ul>
        </section>
        <p v-if="ready && filter.trim() && !groups.length" class="shelf-status" role="status">{{ t('common.noResult') }}</p>
        <button v-if="failed" class="shelf-retry" type="button" @click="refresh">{{ t('common.retry') }}</button>
      </div>
      <footer class="shelf-account"><UserMenu :guide-available="false" /></footer>
    </aside>
  </div>
</template>

<style scoped>
.library-navigation{display:flex;flex:none;min-height:0;height:100%;color:var(--library-ink)}
.library-rail,.library-shelf,.shelf-scroll{display:flex;flex-direction:column;box-sizing:border-box;min-height:0}
.library-rail{align-items:center;gap:var(--app-space-1);width:64px;padding:var(--app-space-4) var(--app-space-1) var(--app-space-3);background:var(--library-rail);border-right:1px solid var(--library-line)}
.rail-brand{display:grid;place-items:center;width:40px;height:40px;margin:0 0 var(--app-space-4);color:var(--library-on-active)}
.rail-item,.shelf-link,.shelf-search,.shelf-group-toggle,.shelf-retry{font:inherit;text-decoration:none;border:0;cursor:pointer}
.rail-item{display:flex;align-items:center;justify-content:center;flex-direction:column;gap:var(--app-space-1);width:100%;min-height:52px;box-sizing:border-box;padding:var(--app-space-1) var(--app-space-1);font-size:var(--app-text-xs);font-weight:500;line-height:1.2;color:var(--library-muted);border-radius:var(--app-radius-md);background:transparent;text-align:center;overflow-wrap:anywhere}
.rail-item:hover,.shelf-search:hover,.shelf-link:hover,.shelf-group-toggle:hover{background:var(--library-hover);color:var(--library-ink)}
.rail-item.current,.shelf-link.selected{background:var(--library-active);color:var(--library-on-active);font-weight:600}
.rail-foot{margin-top:auto;display:flex;align-items:center;flex-direction:column;gap:var(--app-space-2);width:100%}
.rail-icon{width:38px;min-height:38px}
.library-shelf{width:clamp(200px,15vw,232px);background:var(--library-shelf);border-right:1px solid var(--library-line)}
.shelf-heading{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-2);min-height:56px;box-sizing:border-box;padding:var(--app-space-3) var(--app-space-3) var(--app-space-2) var(--app-space-5)}
.shelf-heading h2{margin:0;font-size:var(--app-text-lg);font-weight:600;line-height:1.4}
.shelf-search{display:grid;place-items:center;width:30px;height:30px;border-radius:var(--app-radius-sm);background:transparent;color:var(--library-muted)}
.shelf-input{padding:0 var(--app-space-3) var(--app-space-3)}.shelf-input input{min-width:0;width:100%;box-sizing:border-box;border:1px solid var(--library-line);border-radius:var(--app-radius-sm);padding:var(--app-space-2) var(--app-space-2);background:var(--library-paper);font:inherit;color:var(--library-ink)}
.shelf-scroll{flex:1;overflow-y:auto;padding:0 var(--app-space-3) var(--app-space-5)}
.shelf-shortcuts{display:flex;flex-direction:column;gap:2px;padding-bottom:var(--app-space-3);border-bottom:1px solid var(--library-line)}
.shelf-link{display:flex;align-items:center;gap:var(--app-space-2);min-height:var(--app-nav-row-h);padding:0 var(--app-space-3);box-sizing:border-box;border-radius:var(--app-radius-sm);color:var(--library-ink);line-height:1.4;font-size:var(--app-text-base)}
.shelf-link span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.shelf-link .t-icon{flex:none;color:var(--library-muted)}
.shelf-link.selected .t-icon{color:inherit}
.shelf-group{margin-top:var(--app-space-3)}.shelf-group ul{padding:0;margin:1px 0 0;list-style:none}
.shelf-group-toggle{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-1);width:100%;padding:var(--app-space-2) var(--app-space-3);background:transparent;color:var(--library-muted);font-size:var(--app-text-sm);font-weight:600;border-radius:var(--app-radius-sm);text-align:left}
.shelf-status,.shelf-retry{margin:var(--app-space-3) var(--app-space-2);font-size:var(--app-text-md);color:var(--library-muted)}.shelf-retry{background:transparent;text-align:left;text-decoration:underline}
.shelf-account :deep(.user-avatar){background:var(--library-on-active);color:var(--library-paper)}
.shelf-account :deep(.avatar-placeholder){color:var(--library-paper)}
.shelf-account{position:relative;padding:var(--app-space-2);border-top:1px solid var(--library-line)}
.library-navigation :is(a,button,input):focus-visible{outline:2px solid var(--library-on-active);outline-offset:-2px}
.library-navigation :is(a,button){transition:background-color 120ms ease,color 120ms ease}
@media (min-width:721px) and (max-width:1000px){.library-rail{width:58px}.library-shelf{width:176px}.shelf-heading{padding-inline:var(--app-space-3)}.shelf-scroll{padding-inline:var(--app-space-2)}}
@media (max-width:720px){.library-navigation{height:auto;flex:1}.library-shelf{flex:1;width:auto;min-width:0}.library-rail{width:58px;padding-top:var(--app-space-1)}.shelf-heading{padding:var(--app-space-1) var(--app-space-3) var(--app-space-4)}.shelf-link{min-height:44px}.rail-brand{margin-bottom:var(--app-space-3)}.shelf-search,.shelf-group-toggle{min-height:44px}}
@media (prefers-reduced-motion:reduce){.library-navigation :is(a,button){transition:none}}
</style>
