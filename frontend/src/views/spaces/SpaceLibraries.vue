<script setup lang="ts">
// Personal / department library lists (contract §3.3 GET /libraries).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { bankSpace, useBankMe, type AccessLevel, type LibraryQuery, type LibrarySummary } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ShareStateDot from '@/components/bank/ShareStateDot.vue'
import ListSearch from '@/components/bank/ListSearch.vue'
import FilterPopover, { type FilterGroup, type FilterModel } from '@/components/bank/FilterPopover.vue'
import { formatUpdated, shareStateOf, visibleLibrary } from './libraryDisplay'
import { useLibraryActions } from '@/views/platform/libraryActions'
import LibraryBridge from '@/components/bank/LibraryBridge.vue'
import EmptyState from '@/components/EmptyState.vue'
import LibraryViewSwitch from './LibraryViewSwitch.vue'
import LibraryActionsMenu from './LibraryActionsMenu.vue'

type Sort = NonNullable<LibraryQuery['sort']>
const PAGE_SIZE = 24
const { t } = useI18n()
const route = useRoute(), router = useRouter(), auth = useAuthStore()
const bankMe = useBankMe(), me = bankMe.me
const actions = useLibraryActions()

const space = computed<'personal' | 'department'>(() => route.params.space === 'department' ? 'department' : 'personal')
const isDept = computed(() => space.value === 'department')
const meReady = ref(false)
const noDepartment = computed(() => isDept.value && meReady.value && !me.value?.department)
const canCreate = computed(() => isDept.value ? (me.value?.administered_departments?.length ?? 0) > 0 : auth.hasRole('contributor'))

const q = ref(String(route.query.q || ''))
const sort = ref<Sort>(['updated', 'name', 'popular'].includes(String(route.query.sort)) ? route.query.sort as Sort : 'updated')
const view = ref<'list' | 'grid'>(route.query.view === 'grid' ? 'grid' : 'list')
const page = ref(Math.max(1, Number(route.query.page) || 1))
const LEVELS: AccessLevel[] = ['search_only', 'read', 'download', 'edit', 'manage']
type ShareKey = 'private' | 'granted' | 'department' | 'pending' | 'published'
const SHARE_KEYS: ShareKey[] = ['private', 'granted', 'department', 'pending', 'published']
const listParam = (v: unknown, allowed: readonly string[]) => String(v || '').split(',').filter(x => allowed.includes(x))
// Level and share state narrow the loaded page in the browser (the list API has no such filters).
const levels = ref<string[]>(listParam(route.query.level, LEVELS))
const states = ref<string[]>(listParam(route.query.state, SHARE_KEYS))

const items = ref<LibrarySummary[]>([]), total = ref(0)
const loading = ref(true), failed = ref(false)
const confirmedEmpty = ref(false)
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  loading.value = true; failed.value = false; confirmedEmpty.value = false
  try {
    if (!meReady.value) { await bankMe.ensure(); meReady.value = true }
    if (c.signal.aborted) return
    if (noDepartment.value) { items.value = []; total.value = 0; return }
    const keyword = q.value.trim()
    const r = await bankSpace.libraries({ space: space.value, q: keyword || undefined, sort: sort.value, page: page.value, page_size: PAGE_SIZE }, c.signal)
    if (c.signal.aborted) return
    confirmedEmpty.value = !keyword && r.total === 0
    items.value = (r.items || []).filter(visibleLibrary)
    total.value = r.total <= PAGE_SIZE ? items.value.length : r.total
  } catch {
    if (!c.signal.aborted) { failed.value = true; items.value = []; total.value = 0 }
  } finally {
    if (!c.signal.aborted) loading.value = false
  }
}

function syncUrl() {
  void router.replace({ query: {
    q: q.value.trim() || undefined, sort: sort.value !== 'updated' ? sort.value : undefined,
    view: view.value !== 'list' ? view.value : undefined, page: page.value > 1 ? String(page.value) : undefined,
    level: levels.value.length ? levels.value.join(',') : undefined, state: states.value.length ? states.value.join(',') : undefined,
  } })
}
let typing: ReturnType<typeof setTimeout> | undefined
function onSearch() { clearTimeout(typing); typing = setTimeout(() => { page.value = 1; syncUrl(); void load() }, 300) }
watch(sort, () => { page.value = 1; syncUrl(); void load() })
watch(view, syncUrl)
function onPage(p: number) { page.value = p; syncUrl(); void load() }
watch(space, () => { q.value = ''; levels.value = []; states.value = []; page.value = 1; void load() })
watch([() => auth.currentUserId, actions.libraryRevision], () => { meReady.value = false; void load() }, { immediate: true })
onBeforeUnmount(() => { call?.abort(); clearTimeout(typing) })

const title = computed(() => t(isDept.value ? 'bankHome.spaces.departmentTitle' : 'bankHome.spaces.personalTitle'))
const emptyText = computed(() => q.value.trim() ? t('bankShare.list.emptySearch') : t(isDept.value ? 'bankShare.list.emptyDepartment' : 'bankShare.list.emptyPersonal'))

function shareKeysOf(kb: LibrarySummary): ShareKey[] {
  const s = kb.share_state, keys: ShareKey[] = []
  if ((s?.grant_count ?? 0) > 0) keys.push('granted')
  if (s?.department === 'shared') keys.push('department')
  if (s?.department === 'pending' || s?.plaza === 'pending') keys.push('pending')
  if (s?.plaza === 'published') keys.push('published')
  return keys.length ? keys : ['private']
}
const visible = computed(() => items.value.filter(kb =>
  (!levels.value.length || levels.value.includes(kb.my_level)) &&
  (!states.value.length || shareKeysOf(kb).some(k => states.value.includes(k)))))
const filtering = computed(() => levels.value.length > 0 || states.value.length > 0)
// A filtered miss, a failed request or a partial page is not a new workspace.
const quietStart = computed(() => !loading.value && !failed.value && !q.value && !filtering.value &&
  confirmedEmpty.value && !items.value.length)
// Counts are exact only when the whole list is on this page.
const counted = computed(() => items.value.length >= total.value)
const filterGroups = computed<FilterGroup[]>(() => {
  const n = (pick: (kb: LibrarySummary) => string[], k: string) => counted.value ? items.value.filter(kb => pick(kb).includes(k)).length : undefined
  const groups: FilterGroup[] = [{ key: 'level', label: t('bankShare.filter.level') + '（本页）', type: 'multi',
    options: LEVELS.filter(l => !counted.value || items.value.some(kb => kb.my_level === l) || levels.value.includes(l))
      .map(l => ({ value: l, label: t(`bankSpace.level.${l}`), count: n(kb => [kb.my_level], l) })) }]
  if (items.value.some(canShare)) groups.push({ key: 'state', label: t('bankShare.filter.shareState') + '（本页）', type: 'multi',
    options: SHARE_KEYS.map(k => ({ value: k, label: t(`bankShare.filter.state.${k}`), count: n(shareKeysOf, k) })) })
  groups.push({ key: 'sort', label: t('bankShare.filter.sort'), type: 'single', required: true, neutral: true,
    options: (['updated', 'name'] as Sort[]).map(v => ({ value: v, label: t(`bankHome.spaces.sort.${v}`) })) })
  return groups
})
const filterModel = computed<FilterModel>({
  get: () => ({ level: levels.value, state: states.value, sort: sort.value }),
  set: v => {
    levels.value = (v.level as string[]) || []; states.value = (v.state as string[]) || []
    const nextSort = (v.sort as Sort) || 'updated'
    if (nextSort !== sort.value) sort.value = nextSort; else syncUrl()
  },
})
function clearFilters() { levels.value = []; states.value = []; syncUrl() }
function create() { if (isDept.value) actions.createDepartment(); else actions.createPersonal() }
const open = (kb: LibrarySummary) => router.push({ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } })
const share = (kb: LibrarySummary) => router.push({ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id }, query: { tab: 'access' } })
const canShare = (kb: LibrarySummary) => kb.my_level === 'manage'
const rows = computed(() => visible.value.map(kb => {
  const state = shareStateOf(kb, t)
  return { kb, state, showShareState: canShare(kb) || state.tone === 'pending' }
}))
const rowMenu = (kb: LibrarySummary) => [
  { content: t('bankHome.spaces.copyLink'), value: 'copy' },
  ...(canShare(kb) ? [{ content: t('bankHome.spaces.accessSettings'), value: 'access' }] : []),
]
async function onRowMenu(kb: LibrarySummary, value: string) {
  if (value === 'access') { void share(kb); return }
  const href = new URL(router.resolve({ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }).href, window.location.href).href
  try { await navigator.clipboard.writeText(href); MessagePlugin.success(t('bankHome.spaces.copied'), 2000) }
  catch { MessagePlugin.warning(t('bankHome.spaces.copyFailed')) }
}
function clearSearch() { q.value = ''; onSearch() }
const owner = (kb: LibrarySummary) => kb.owner?.department_name ||
  ((kb.owner?.user_id === me.value?.user_id || isDept.value) && me.value?.department?.name) || '未标注'
</script>

<template>
  <main class="spaces" :data-space="space" aria-labelledby="spaces-title">
    <div class="spaces__inner">
      <header class="spaces__head">
        <h1 id="spaces-title" class="spaces__title">
          {{ title }}
          <span v-if="isDept && meReady && me?.department?.name" class="spaces__department">
            <KxzIcon name="building" size="16px" />{{ me.department.name }}
          </span>
          <span v-if="!loading && !failed && !noDepartment && !quietStart" class="spaces__count">
            {{ filtering ? '本页 ' : '' }}{{ filtering ? visible.length : total }} 个
          </span>
        </h1>
        <div v-if="!noDepartment && !quietStart" class="spaces__actions">
          <ListSearch v-model="q" class="spaces__search" :placeholder="t(isDept ? 'bankHome.spaces.searchDepartment' : 'bankHome.spaces.searchPersonal')" @update:model-value="onSearch" />
          <FilterPopover v-model="filterModel" variant="library" label="筛选与排序" :groups="filterGroups" :defaults="{ sort: 'updated' }" />
          <LibraryViewSwitch v-model="view" />
          <t-button v-if="canCreate && items.length" class="spaces__new" theme="primary" :aria-label="isDept ? t('bankHome.spaces.createDepartment') : t('bankHome.spaces.createPersonal')" @click="create">
            <template #icon><KxzIcon name="add" /></template>
            <span class="spaces__new-label">{{ t('bankShare.list.create') }}</span>
          </t-button>
        </div>
      </header>

      <EmptyState v-if="noDepartment" class="empty first-use" icon="building" :title="t('bankShare.list.noDepartment')" :description="t('bankHome.spaces.noDepartmentAction')">
        <template #icon><LibraryBridge /></template>
        <t-button variant="outline" @click="router.push({name:'plaza'})">浏览共享广场</t-button>
      </EmptyState>
      <template v-else>
        <div v-if="loading && view === 'list'" class="surface" aria-hidden="true">
          <div v-for="n in 4" :key="n" class="sk-row">
            <span class="app-skeleton sk-glyph" /><span class="sk-text"><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--short" /></span>
            <span class="app-skeleton sk-chip" />
          </div>
        </div>
        <ul v-else-if="loading" class="grid" aria-hidden="true">
          <li v-for="n in 6" :key="n" class="card card--skeleton">
            <span class="app-skeleton sk-glyph" /><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--short" />
          </li>
        </ul>
        <EmptyState v-else-if="failed" class="empty" role="alert" icon="error-circle" :title="t('bankHome.state.loadFailed')">
          <t-button variant="outline" @click="load">{{ t('bankHome.state.retry') }}</t-button>
        </EmptyState>
        <EmptyState v-else-if="items.length && !visible.length" class="empty" icon="filter" :title="t('bankShare.filter.empty')">
          <t-button variant="outline" @click="clearFilters">{{ t('bankShare.filter.clear') }}</t-button>
        </EmptyState>
        <EmptyState v-else-if="!items.length" class="empty" :class="{ 'first-use': quietStart }" :icon="q.trim() ? 'search' : isDept ? 'building' : 'folder-open'" :title="emptyText"
          :description="quietStart && canCreate ? isDept ? '部门创建的库和审批通过的共享库会出现在这里。' : '创建后仅自己可见。' : undefined">
          <template v-if="quietStart" #icon><LibraryBridge /></template>
          <t-button v-if="q.trim()" variant="outline" @click="clearSearch">{{ t('bankHome.spaces.clearSearch') }}</t-button>
          <t-button v-else-if="filtering" variant="outline" @click="clearFilters">{{ t('bankShare.filter.clear') }}</t-button>
          <t-button v-else-if="canCreate" theme="primary" @click="create">
            <template #icon><KxzIcon name="add" /></template>{{ isDept ? t('bankHome.spaces.createDepartment') : t('bankHome.spaces.createPersonal') }}
          </t-button>
          <t-button v-else variant="outline" @click="router.push({name:'plaza'})">浏览共享广场</t-button>
        </EmptyState>

        <div v-else-if="view === 'list'" class="surface" role="table" :aria-label="title">
          <div class="lrow lrow--head" role="row">
            <span role="columnheader">{{ t('bankHome.spaces.columns.name') }}</span>
            <span role="columnheader" class="c-owner">所属部门</span>
            <span role="columnheader" class="c-status">我的权限</span>
            <span role="columnheader" class="c-share">共享状态</span>
            <span role="columnheader" class="c-num">{{ t('bankHome.spaces.columns.documents') }}</span>
            <span role="columnheader" class="c-num c-time">{{ t('bankHome.spaces.columns.updated') }}</span>
            <span role="columnheader" class="c-act"><span class="sr-only">{{ t('bankHome.spaces.columns.actions') }}</span></span>
          </div>
          <div class="lrows" role="rowgroup">
            <div v-for="{ kb, state, showShareState } in rows" :key="kb.kb_id" class="lrow" role="row" @click="open(kb)">
              <span role="cell" class="c-name">
                <span class="glyph" aria-hidden="true"><KxzIcon :name="kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="22px" /></span>
                <span class="c-text">
                  <RouterLink class="c-title" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }" @click.stop>{{ kb.name }}</RouterLink>
                  <small v-if="kb.description" class="description" :title="kb.description">{{ kb.description }}</small>
                  <small v-else-if="!canShare(kb) && kb.owner?.user_id" class="description">{{ t('bankHome.spaces.sharedBy', { name: kb.owner.name }) }}</small>
                  <small class="compact-meta">{{ owner(kb) }} · {{ kb.document_count }} 篇 · {{ formatUpdated(kb.updated_at, t) }}</small>
                </span>
              </span>
              <span role="cell" class="c-owner"><span class="ellipsis" :title="owner(kb)">{{ owner(kb) }}</span></span>
              <span role="cell" class="c-status">
                <AccessLevelTag :level="kb.my_level" exact hint />
              </span>
              <span role="cell" class="c-share">
                <ShareStateDot v-if="showShareState" v-bind="state" />
                <span v-else class="withheld" aria-label="未显示共享状态" title="未显示共享状态">—</span>
              </span>
              <span role="cell" class="c-num">{{ kb.document_count ?? 0 }}</span>
              <span role="cell" class="c-num c-time">{{ formatUpdated(kb.updated_at, t) }}</span>
              <span role="cell" class="c-act" @click.stop>
                <span class="c-act__inner">
                  <LibraryActionsMenu :options="rowMenu(kb)" :label="t('bankHome.spaces.more')" @select="onRowMenu(kb, $event)" />
                </span>
              </span>
            </div>
          </div>
        </div>

        <ul v-else class="grid">
          <li v-for="{ kb, state, showShareState } in rows" :key="kb.kb_id" class="card">
            <RouterLink class="card__main" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">
              <span class="card__top">
                <span class="glyph glyph--lg" aria-hidden="true"><KxzIcon :name="kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="18px" /></span>
                <KxzIcon class="card__open" name="arrow-right" size="16px" aria-hidden="true" />
              </span>
              <strong class="card__title" :title="kb.name">{{ kb.name }}</strong>
              <span v-if="kb.description" class="card__desc">{{ kb.description }}</span>
              <span class="card__meta">{{ owner(kb) }} · {{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }} · {{ formatUpdated(kb.updated_at, t) }}</span>
            </RouterLink>
            <div class="card__foot">
              <AccessLevelTag :level="kb.my_level" exact hint />
              <ShareStateDot v-if="showShareState" v-bind="state" />
              <span class="card__actions">
                <LibraryActionsMenu :options="rowMenu(kb)" :label="t('bankHome.spaces.more')" @select="onRowMenu(kb, $event)" />
              </span>
            </div>
          </li>
        </ul>

        <t-pagination v-if="!loading && !failed && total > PAGE_SIZE" class="spaces__pager" :total="total" :current="page"
          :page-size="PAGE_SIZE" :show-page-size="false" size="small" @current-change="onPage" />
      </template>
    </div>
  </main>
</template>

<style scoped>
.spaces{flex:1;min-height:0;min-width:0;overflow:auto;background:var(--kx-paper);color:var(--kx-ink)}
.spaces__inner{max-width:1320px;box-sizing:border-box;margin-inline:auto;padding:32px}
.spaces__head{display:flex;align-items:center;justify-content:space-between;gap:12px 16px;flex-wrap:wrap;margin-bottom:24px}
.spaces__title{display:flex;flex-wrap:wrap;align-items:baseline;gap:8px;min-width:0;margin:0;font:600 var(--app-text-4xl)/32px var(--kx-font)}
.spaces__department{display:flex;align-items:center;gap:6px;margin-inline:4px;padding-left:16px;border-left:1px solid var(--kx-line);font:500 var(--app-text-base)/20px var(--kx-font);color:var(--kx-sub);overflow-wrap:anywhere}
.spaces__count{color:var(--kx-note);font:500 var(--app-text-sm)/20px var(--kx-font);font-variant-numeric:tabular-nums}
.spaces__actions{display:flex;align-items:center;gap:8px;min-width:0;max-width:100%}
.spaces__search{box-sizing:border-box;height:36px;border-color:var(--kx-edge);border-radius:var(--app-radius-lg)}
@media(min-width:721px){.spaces__new{display:none}}
.lrow{--cols:minmax(0,1fr) minmax(104px,14%) 104px 128px 56px 96px 36px;display:grid;grid-template-columns:var(--cols);align-items:center;gap:12px;min-height:64px;padding:10px 12px;box-sizing:border-box;border-bottom:1px solid var(--kx-line);cursor:pointer;font:400 var(--app-text-sm)/20px var(--kx-font);color:var(--kx-sub);transition:background-color var(--app-motion-instant) var(--kx-ease)}
.lrow:not(.lrow--head):hover{background:var(--kx-hover)}
.lrow--head{position:sticky;top:0;z-index:1;min-height:40px;padding-block:0;cursor:default;background:var(--kx-paper);font-weight:500;color:var(--kx-note)}
.lrow--head>:first-child{padding-left:40px}
.c-name{display:flex;align-items:center;gap:12px;min-width:0}
.glyph{display:grid;place-items:center;flex:none;width:28px;height:28px;color:var(--kx-ink)}
.glyph--lg{width:22px;height:22px}
.c-text{display:grid;min-width:0}
.c-title{justify-self:start;max-width:100%;color:var(--kx-ink);font:600 var(--app-text-label)/24px var(--kx-font);text-decoration:none;overflow-wrap:anywhere}
.c-title:hover{text-decoration:underline;text-underline-offset:3px}
.c-text small{font-size:var(--app-text-sm);line-height:20px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.c-owner{min-width:0;overflow-wrap:anywhere}
.c-status,.c-share{display:flex;min-width:0;align-items:center}
.spaces :deep(.status-badge){min-block-size:20px;padding:0;gap:6px;font:500 var(--app-text-sm)/20px var(--kx-font);background:none}
.spaces :deep(.access-level){color:var(--kx-ink)}
.spaces :deep(.access-level .t-icon){font-size:var(--app-text-label)!important}
.spaces :deep(.share-state-dot .t-icon),.spaces :deep(.share-state-dot .status-badge__dot){display:none}
.spaces :deep(.share-state-dot)::before{content:'';width:6px;height:6px;border-radius:50%;background:currentColor;flex:none}
.spaces :deep(.share-state-dot[data-tone="ok"]){color:var(--kx-ok)}
.spaces :deep(.share-state-dot[data-tone="pending"]){color:var(--kx-warn)}
.spaces :deep(.share-state-dot[data-tone="idle"]),.withheld{color:var(--kx-note)}
.c-num{justify-self:end;white-space:nowrap;font-variant-numeric:tabular-nums}
.c-act{display:flex;justify-content:flex-end}
.c-act__inner,.card__actions{--app-icon-button:36px;display:inline-flex;align-items:center}
.compact-meta{display:none}
.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.sk-row{display:flex;align-items:center;gap:12px;min-height:64px;padding:0 12px;border-top:1px solid var(--app-line)}
.sk-row:first-child{border-top:0}
.sk-glyph{flex:none;display:block;width:28px;height:28px;border-radius:var(--app-radius-sm)}
.sk-text{flex:1;display:grid;gap:4px}
.sk-line{display:block;width:36%;height:12px}
.sk-line--short{width:56%;height:8px}
.sk-chip{display:block;width:72px;height:20px;border-radius:var(--app-radius-pill)}
.empty.first-use{box-sizing:border-box;min-height:clamp(272px,50vh,480px);padding-block:32px}
.first-use :deep(.wk-empty-state__icon){width:124px;height:76px;margin-bottom:8px}
.first-use :deep(.wk-empty-state__title){font-size:var(--kx-profile-name);line-height:26px}
.first-use :deep(.wk-empty-state__actions){margin-top:12px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,240px),1fr));gap:16px;margin:0;padding:0;list-style:none}
.card{display:flex;flex-direction:column;box-sizing:border-box;min-width:0;min-height:152px;background:var(--kx-paper);border:1px solid var(--kx-line);border-radius:var(--app-radius-xl);transition:transform var(--app-motion-instant) var(--kx-ease),border-color var(--app-motion-instant) var(--kx-ease)}
.card:not(.card--skeleton):is(:hover,:focus-within){border-color:var(--kx-edge)}
@media(hover:hover) and (pointer:fine) and (prefers-reduced-motion:no-preference){
  .card:not(.card--skeleton):hover{transform:translateY(-2px)}
  .card:not(.card--skeleton):active{transform:none;transition-duration:var(--app-motion-press)}
}
.card--skeleton{display:grid;gap:12px;padding:16px;align-content:start}
.card__main{display:grid;gap:8px;align-content:start;flex:1;padding:16px;color:inherit;text-decoration:none;border-radius:var(--app-radius-xl) 12px 0 0}
.card__top{display:flex;align-items:center;justify-content:space-between}
.card__open{color:var(--kx-sub)}
.card__title{min-width:0;font:600 var(--app-text-lg)/24px var(--kx-font);overflow-wrap:anywhere}
.card__desc,.card__meta{min-width:0;color:var(--kx-sub);font:400 var(--app-text-sm)/20px var(--kx-font);overflow-wrap:anywhere}
.card__desc{display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.card__meta{font-variant-numeric:tabular-nums}
.card__foot{display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-inline:16px;border-top:1px solid var(--kx-line);padding-block:8px}
.card__actions{margin-left:auto}
.spaces__pager{margin-top:16px}
.spaces :is(a,button):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px;transition:none}
@media(max-width:1180px){
  .lrow{--cols:minmax(0,1fr) 104px 128px 36px}
  .lrow .c-owner,.lrow .c-num,.description{display:none}
  .c-text .compact-meta{display:block;font-size:var(--app-text-xs);line-height:18px}
}
@media(max-width:1000px){
  .lrow{--cols:auto minmax(0,1fr) 36px;gap:4px 12px}
  .lrow--head{display:none}
  .c-name{grid-column:1/3}
  .c-status{grid-row:2;grid-column:1;padding-left:40px}
  .c-share{grid-row:2;grid-column:2}
  .c-act{grid-row:1/3;grid-column:3}
}
@media(max-width:720px){
  .spaces__inner{padding:16px}
  .spaces__actions{flex:1 1 100%;--app-control-h:44px;flex-wrap:wrap;gap:8px}
  .spaces__search{flex:1 1 100%;width:auto;height:44px}
  .spaces__new,.empty :deep(.t-button){min-height:44px}
}
@media(max-width:720px),(pointer:coarse){
  .c-act__inner,.card__actions{--app-icon-button:44px}
}
@media(max-width:1000px){
  .lrow{padding-inline:4px;--cols:auto minmax(0,1fr) 44px;column-gap:8px}
}
@media(prefers-reduced-motion:reduce){.lrow{transition:none}}
</style>
