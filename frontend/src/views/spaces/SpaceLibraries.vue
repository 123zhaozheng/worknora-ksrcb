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
import AppIconButton from '@/components/AppIconButton.vue'
import { useLibraryActions } from '@/views/platform/libraryActions'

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
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    if (!meReady.value) { await bankMe.ensure(); meReady.value = true }
    if (c.signal.aborted) return
    if (noDepartment.value) { items.value = []; total.value = 0; return }
    const r = await bankSpace.libraries({ space: space.value, q: q.value.trim() || undefined, sort: sort.value, page: page.value, page_size: PAGE_SIZE }, c.signal)
    if (c.signal.aborted) return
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
// Counts are exact only when the whole list is on this page.
const counted = computed(() => items.value.length >= total.value)
const filterGroups = computed<FilterGroup[]>(() => {
  const n = (pick: (kb: LibrarySummary) => string[], k: string) => counted.value ? items.value.filter(kb => pick(kb).includes(k)).length : undefined
  const groups: FilterGroup[] = [{ key: 'level', label: t('bankShare.filter.level'), type: 'multi',
    options: LEVELS.filter(l => !counted.value || items.value.some(kb => kb.my_level === l) || levels.value.includes(l))
      .map(l => ({ value: l, label: t(`bankSpace.level.${l}`), count: n(kb => [kb.my_level], l) })) }]
  if (items.value.some(canShare)) groups.push({ key: 'state', label: t('bankShare.filter.shareState'), type: 'multi',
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
  try { await navigator.clipboard.writeText(href); MessagePlugin.success(t('bankHome.spaces.copied')) }
  catch { MessagePlugin.warning(t('bankHome.spaces.copyFailed')) }
}
function clearSearch() { q.value = ''; onSearch() }
// The first data arrival staggers in; later reloads (sort, search) just swap.
const firstPaint = ref(true)
watch(loading, (now, before) => { if (before && !now) setTimeout(() => { firstPaint.value = false }, 600) })
const owner = (kb: LibrarySummary) => kb.owner?.department_name ||
  ((kb.owner?.user_id === me.value?.user_id || isDept.value) && me.value?.department?.name) || '未标注'
</script>

<template>
  <main class="spaces" :data-space="space" aria-labelledby="spaces-title">
    <div class="spaces__inner app-enter">
      <header class="spaces__head">
        <h1 id="spaces-title" class="spaces__title">{{ title }}<span v-if="!loading && !noDepartment" class="spaces__count" :aria-label="t('bankHome.spaces.total', { count: filtering ? visible.length : total })">{{ filtering ? visible.length : total }}</span></h1>
        <div class="spaces__actions">
          <template v-if="!noDepartment">
            <ListSearch v-model="q" class="spaces__search" :placeholder="t(isDept ? 'bankHome.spaces.searchDepartment' : 'bankHome.spaces.searchPersonal')" @update:model-value="onSearch" />
            <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ sort: 'updated' }" />
            <div role="group" class="spaces__view" :aria-label="t('bankHome.spaces.viewLabel')">
              <AppIconButton icon="view-list" size="16px" :label="t('bankHome.spaces.viewList')" :aria-pressed="view === 'list'" @click="view = 'list'" />
              <AppIconButton icon="view-module" size="16px" :label="t('bankHome.spaces.viewGrid')" :aria-pressed="view === 'grid'" @click="view = 'grid'" />
            </div>
          </template>
          <t-button v-if="canCreate && !noDepartment && items.length" class="spaces__new" theme="primary" :aria-label="isDept ? t('bankHome.spaces.createDepartment') : t('bankHome.spaces.createPersonal')" @click="create">
            <template #icon><t-icon name="add" /></template>
            <span class="spaces__new-label">{{ t('bankShare.list.create') }}</span>
          </t-button>
        </div>
      </header>

      <div v-if="noDepartment" class="empty">
        <span class="empty__icon" aria-hidden="true"><t-icon name="building" size="22px" /></span>
        <h2>{{ t('bankShare.list.noDepartment') }}</h2>
        <p>{{ t('bankHome.spaces.noDepartmentAction') }}</p>
        <t-button variant="outline" @click="router.push({name:'plaza'})">浏览共享广场</t-button>
      </div>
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
        <div v-else-if="failed" class="empty" role="alert">
          <span class="empty__icon" aria-hidden="true"><t-icon name="error-circle" size="22px" /></span>
          <h2>{{ t('bankHome.state.loadFailed') }}</h2>
          <t-button variant="outline" @click="load">{{ t('bankHome.state.retry') }}</t-button>
        </div>
        <div v-else-if="items.length && !visible.length" class="empty">
          <span class="empty__icon" aria-hidden="true"><t-icon name="filter" size="22px" /></span>
          <h2>{{ t('bankShare.filter.empty') }}</h2>
          <t-button variant="outline" @click="clearFilters">{{ t('bankShare.filter.clear') }}</t-button>
        </div>
        <div v-else-if="!items.length" class="empty">
          <span class="empty__icon" aria-hidden="true"><t-icon :name="q.trim() ? 'search' : (isDept ? 'building' : 'folder-open')" size="22px" /></span>
          <h2>{{ emptyText }}</h2>
          <t-button v-if="q.trim()" variant="outline" @click="clearSearch">{{ t('bankHome.spaces.clearSearch') }}</t-button>
          <t-button v-else-if="canCreate" theme="primary" @click="create">
            <template #icon><t-icon name="add" /></template>{{ isDept ? t('bankHome.spaces.createDepartment') : t('bankHome.spaces.createPersonal') }}
          </t-button>
          <t-button v-else variant="outline" @click="router.push({name:'plaza'})">浏览共享广场</t-button>
        </div>

        <div v-else-if="view === 'list'" class="surface" role="table" :aria-label="title">
          <div class="lrow lrow--head" role="row">
            <span role="columnheader">{{ t('bankHome.spaces.columns.name') }}</span>
            <span role="columnheader" class="c-owner">所属部门</span>
            <span role="columnheader" class="c-status">{{ t('bankHome.spaces.columns.status') }}</span>
            <span role="columnheader" class="c-num">{{ t('bankHome.spaces.columns.documents') }}</span>
            <span role="columnheader" class="c-num c-time">{{ t('bankHome.spaces.columns.updated') }}</span>
            <span role="columnheader" class="c-act"><span class="sr-only">{{ t('bankHome.spaces.columns.actions') }}</span></span>
          </div>
          <div class="lrows" :class="{ 'app-stagger': firstPaint }">
            <div v-for="({ kb, state, showShareState }, i) in rows" :key="kb.kb_id" class="lrow app-reveal-host" role="row" :style="{ '--i': i }" @click="open(kb)">
              <span role="cell" class="c-name">
                <span class="glyph" aria-hidden="true"><t-icon :name="kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="16px" /></span>
                <span class="c-text">
                  <RouterLink class="c-title" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }" @click.stop>{{ kb.name }}</RouterLink>
                  <small v-if="kb.description || (!canShare(kb) && kb.owner?.user_id)" class="description">{{ kb.description }}<template v-if="!canShare(kb) && kb.owner?.user_id"> · {{ t('bankHome.spaces.sharedBy', { name: kb.owner.name }) }}</template></small>
                  <small class="compact-meta">{{ owner(kb) }} · {{ kb.document_count }} 篇 · {{ formatUpdated(kb.updated_at, t) }}</small>
                </span>
              </span>
              <span role="cell" class="c-owner"><span class="ellipsis" :title="owner(kb)">{{ owner(kb) }}</span></span>
              <span role="cell" class="c-status">
                <AccessLevelTag :level="kb.my_level" hint />
                <ShareStateDot v-if="showShareState" v-bind="state" />
              </span>
              <span role="cell" class="c-num">{{ kb.document_count ?? 0 }}</span>
              <span role="cell" class="c-num c-time">{{ formatUpdated(kb.updated_at, t) }}</span>
              <span role="cell" class="c-act" @click.stop>
                <span class="c-act__inner app-reveal">
                  <AppIconButton v-if="canShare(kb)" class="row-direct" icon="share" :label="t('bankHome.spaces.accessSettings')" @click="share(kb)" />
                  <AppIconButton class="row-direct" icon="link" :label="t('bankHome.spaces.copyLink')" @click="onRowMenu(kb, 'copy')" />
                  <t-dropdown :options="rowMenu(kb)" trigger="click" placement="bottom-right" @click="(o: any) => onRowMenu(kb, String(o.value))">
                    <AppIconButton class="row-more" icon="ellipsis" :label="t('bankHome.spaces.more')" aria-haspopup="menu" />
                  </t-dropdown>
                </span>
              </span>
            </div>
          </div>
        </div>

        <ul v-else class="grid" :class="{ 'app-stagger': firstPaint }">
          <li v-for="({ kb, state, showShareState }, i) in rows" :key="kb.kb_id" class="card app-lift" :style="{ '--i': i }">
            <RouterLink class="card__main" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">
              <span class="card__top">
                <span class="glyph glyph--lg" aria-hidden="true"><t-icon :name="kb.type === 'faq' ? 'chat-bubble-help' : 'book'" size="18px" /></span>
                <span class="card__open app-reveal" aria-hidden="true">{{ t('bankHome.spaces.open') }}<t-icon name="arrow-right" size="14px" /></span>
              </span>
              <strong class="card__title" :title="kb.name">{{ kb.name }}</strong>
              <span class="card__desc" :class="{ 'is-empty': !kb.description }">{{ kb.description || t('bankHome.spaces.noDescription') }}</span>
              <span class="card__meta">{{ owner(kb) }} · {{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }} · {{ formatUpdated(kb.updated_at, t) }}</span>
            </RouterLink>
            <div class="card__foot">
              <AccessLevelTag :level="kb.my_level" hint />
              <ShareStateDot v-if="showShareState" v-bind="state" />
              <span class="card__actions">
                <AppIconButton v-if="canShare(kb)" icon="share" :label="t('bankHome.spaces.accessSettings')" @click="share(kb)" />
                <AppIconButton icon="link" :label="t('bankHome.spaces.copyLink')" @click="onRowMenu(kb, 'copy')" />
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
.spaces{box-sizing:border-box;flex:1;min-height:0;min-width:0;overflow:auto;padding:var(--app-space-8) var(--app-page-pad) var(--app-space-10);background:var(--app-bg);color:var(--app-ink)}
.spaces__inner{max-width:1200px;margin:0 auto}
.spaces__view{--app-icon-button-width:34px;--app-icon-button-height:30px;display:inline-flex;gap:2px;padding:3px;border-radius:var(--app-radius-md);background:var(--app-sidebar);flex:none}
.spaces__head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-3) var(--app-space-4);flex-wrap:wrap;margin-bottom:var(--app-space-5)}
.spaces__title{display:flex;align-items:baseline;gap:var(--app-space-2);min-width:0;margin:0;font-size:var(--app-page-title);font-weight:600;line-height:1.3;letter-spacing:-.01em}
.spaces__count{color:var(--app-ink-3);font-size:var(--app-text-lg);font-weight:400;font-variant-numeric:tabular-nums;letter-spacing:0}
.spaces__actions{display:flex;align-items:center;gap:var(--app-space-2);min-width:0}
@media(min-width:721px){.spaces__new{display:none}}
.spaces__head{background:color-mix(in srgb,var(--app-space-personal) 28%,transparent);padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-lg)}
[data-space=department] .spaces__head{background:color-mix(in srgb,var(--app-space-department) 28%,transparent)}
.surface{border-block:1px solid var(--app-line)}
.lrow{--cols:minmax(0,1fr) minmax(120px,16%) 190px 56px 96px 76px;display:grid;grid-template-columns:var(--cols);align-items:center;gap:var(--app-space-3);min-height:var(--app-row-h);padding:var(--app-space-1) var(--app-space-3);box-sizing:border-box;border-top:1px solid var(--app-line);cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.lrow:not(.lrow--head){line-height:1.4}
.lrow .glyph{background:none;border:0;width:20px}
.lrow .c-owner{color:var(--app-ink-2)}
.compact-meta{display:none}
.lrows>.lrow:first-child{border-top:0}
.lrow:hover:not(.lrow--head){background:color-mix(in srgb,var(--app-hover) 60%,var(--app-surface))}
.lrow--head{min-height:38px;padding-block:0;border-top:0;border-bottom:1px solid var(--app-line);cursor:default;color:var(--app-ink-3);font-size:var(--app-text-sm);font-weight:500}
.c-name{display:flex;align-items:center;gap:var(--app-space-3);min-width:0}
.glyph{display:grid;place-items:center;flex:none;width:32px;height:32px;border-radius:var(--app-radius-md);background:var(--app-sidebar);border:1px solid var(--app-line);color:var(--app-ink-2);box-sizing:border-box}
.glyph--lg{width:40px;height:40px;border-radius:var(--app-radius-lg)}
.c-text{display:grid;gap:2px;min-width:0}
.c-title{justify-self:start;max-width:100%;color:var(--app-ink);font-size:var(--app-text-base);font-weight:500;text-decoration:none;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.c-title:hover{text-decoration:underline;text-underline-offset:3px}
.c-text small{color:var(--app-ink-2);font-size:var(--app-text-sm);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.c-text small.is-empty,.card__desc.is-empty{color:var(--app-ink-3)}
.c-owner{display:flex;align-items:center;gap:var(--app-space-1);min-width:0;color:var(--app-ink-3);font-size:var(--app-text-sm)}
.c-owner .t-icon{flex:none}
.ellipsis{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.c-status{display:flex;align-items:center;gap:var(--app-space-3);min-width:0;flex-wrap:wrap}
.c-num{justify-self:end;color:var(--app-ink-2);font-size:var(--app-text-sm);white-space:nowrap;font-variant-numeric:tabular-nums}
.lrow--head .c-num{color:var(--app-ink-3)}
.c-act{display:flex;justify-content:flex-end}
.c-act__inner,.card__actions{--app-icon-button:34px;display:inline-flex;align-items:center;gap:var(--app-space-1)}
.c-act :deep(.row-more){display:none}
.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.sk-row{display:flex;align-items:center;gap:var(--app-space-3);min-height:60px;padding:0 var(--app-space-4);border-top:1px solid var(--app-line)}
.sk-row:first-child{border-top:0}
.sk-glyph{flex:none;display:block;width:32px;height:32px;border-radius:var(--app-radius-md)}
.sk-text{flex:1;display:grid;gap:6px}
.sk-line{display:block;width:36%;height:12px}
.sk-line--short{width:56%;height:10px}
.sk-chip{display:block;width:72px;height:20px;border-radius:var(--app-radius-pill)}
.empty{display:grid;justify-items:center;gap:var(--app-space-2);padding:var(--app-space-10) var(--app-space-4);text-align:center;background:var(--app-surface);border:1px dashed var(--app-line-strong);border-radius:var(--app-radius-xl)}
.empty__icon{display:grid;place-items:center;width:48px;height:48px;margin-bottom:var(--app-space-2);border-radius:var(--app-radius-xl);background:var(--app-sidebar);border:1px solid var(--app-line);color:var(--app-ink-2)}
.empty h2{margin:0;font-size:var(--app-text-lg);font-weight:600}
.empty p{margin:0 0 var(--app-space-2);max-width:420px;color:var(--app-ink-2);font-size:var(--app-text-md);line-height:1.6}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:var(--app-space-4);margin:0;padding:0;list-style:none}
@media (min-width:1280px){.grid{grid-template-columns:repeat(3,minmax(0,1fr))}}
.card{display:flex;flex-direction:column;min-width:0;background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);box-shadow:var(--app-elev-1)}
.card--skeleton{display:grid;gap:var(--app-space-3);padding:var(--app-space-4);min-height:180px;align-content:start}
.card__main{display:grid;gap:var(--app-space-2);flex:1;padding:var(--app-space-4) var(--app-space-4) var(--app-space-3);color:inherit;text-decoration:none;border-radius:var(--app-radius-xl) var(--app-radius-xl) 0 0}
.card__top{display:flex;align-items:center;justify-content:space-between;margin-bottom:var(--app-space-1)}
.card__open{display:inline-flex;align-items:center;gap:2px;color:var(--app-ink);font-size:var(--app-text-sm);font-weight:500}
.card__title{font-size:var(--app-text-base);font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.card__desc{min-height:40px;color:var(--app-ink-2);font-size:var(--app-text-md);line-height:1.55;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.card__meta{color:var(--app-ink-3);font-size:var(--app-text-sm);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-variant-numeric:tabular-nums}
.card__foot{display:flex;align-items:center;gap:var(--app-space-3);flex-wrap:wrap;min-height:44px;padding:0 var(--app-space-3) 0 var(--app-space-4);box-sizing:border-box;border-top:1px solid var(--app-line)}
.card__actions{margin-left:auto}
.spaces__pager{margin-top:var(--app-space-4)}
.spaces :is(a,button):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
@media (max-width:1180px){.lrow{--cols:minmax(0,1fr) 180px 76px}.lrow .c-owner,.lrow .c-num,.description{display:none}.compact-meta{display:block}}
@media (max-width:900px){
  .lrow,.surface--owner .lrow{--cols:minmax(0,1fr) auto auto;gap:var(--app-space-1)}
  .c-time,.c-act :deep(.row-direct){display:none}
  .c-act :deep(.row-more){display:inline-flex}
  .c-act__inner{opacity:1;--app-icon-button:40px}
}
@media (max-width:720px){
  .spaces{padding:var(--app-space-5) var(--app-space-4) var(--app-space-8)}
  .spaces__actions{flex:1 1 100%;--app-control-h:44px;gap:var(--app-space-1)}
  .spaces__search{flex:1 1 0;width:auto;min-width:0}
  .spaces__new{margin-left:0}
  .spaces__new-label{display:none}
  .spaces__new{width:var(--app-control-h);height:var(--app-control-h);padding:0}
  .spaces__view{--app-icon-button-width:40px;--app-icon-button-height:40px}
  .lrow{min-height:64px;padding-inline:var(--app-space-3)}
  .lrow--head{display:none}
  .c-status{justify-content:flex-end}
  .lrow{--cols:minmax(0,1fr) auto}
  .c-status{grid-row:2;grid-column:1;justify-content:flex-start;padding-left:32px}
  .c-act{grid-row:1/3;grid-column:2}
}
@media (max-width:380px){
  .lrow,.surface--owner .lrow{--cols:minmax(0,1fr) auto}
  .c-status{grid-row:2;grid-column:1;justify-content:flex-start;padding-left:calc(32px + var(--app-space-3))}
  .c-act{grid-row:1/3;grid-column:2}
  .spaces__actions:has(.spaces__new){flex-wrap:wrap}
  .spaces__actions:has(.spaces__new) .spaces__search{flex-basis:calc(100% - 52px)}
  .spaces__actions:has(.spaces__new) .spaces__new{margin-left:auto}
}
</style>
