<script setup lang="ts">
// Shared knowledge plaza (contract §1.1 / §3.3, mockup 07_plaza).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { bankSpace, PLAZA_CATEGORIES, type AccessLevel, type LibraryQuery, type LibrarySummary } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ShelfIllustration from '@/components/bank/ShelfIllustration.vue'
import EmptyState from '@/components/EmptyState.vue'
import LibraryViewSwitch from '@/views/spaces/LibraryViewSwitch.vue'
import { formatUpdated, visibleLibrary } from '@/views/spaces/libraryDisplay'
import { listKnowledgeFiles } from '@/api/knowledge-base'
import ListSearch from '@/components/bank/ListSearch.vue'
import FilterPopover, { type FilterGroup, type FilterModel } from '@/components/bank/FilterPopover.vue'
import { useLibraryActions } from '@/views/platform/libraryActions'

type Sort = NonNullable<LibraryQuery['sort']>
const PAGE_SIZE = 24
const { t } = useI18n()
const route = useRoute(), router = useRouter(), auth = useAuthStore()
const { libraryRevision } = useLibraryActions()

const q = ref(String(route.query.q || ''))
const category = ref<string>((PLAZA_CATEGORIES as readonly string[]).includes(String(route.query.category)) ? String(route.query.category) : '')
const sort = ref<Sort>(['updated', 'name', 'popular'].includes(String(route.query.sort)) ? route.query.sort as Sort : 'popular')
const page = ref(Math.max(1, Number(route.query.page) || 1))
const view = ref<'list' | 'grid'>(route.query.view === 'grid' ? 'grid' : 'list')
const LEVELS: AccessLevel[] = ['search_only', 'read', 'download', 'edit', 'manage']
// Level narrows the loaded page in the browser (the list API has no level filter).
const levels = ref<string[]>(String(route.query.level || '').split(',').filter(x => (LEVELS as string[]).includes(x)))

const items = ref<LibrarySummary[]>([]), total = ref(0), loading = ref(true), failed = ref(false)
// Only a completed, unfiltered first page can replace the search toolbar.
const emptyPlaza = ref(false)
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  const unfiltered = !q.value.trim() && !category.value && page.value === 1
  loading.value = true; failed.value = false
  try {
    const r = await bankSpace.libraries({ space: 'plaza', q: q.value.trim() || undefined, category: category.value || undefined, sort: sort.value, page: page.value, page_size: PAGE_SIZE }, c.signal)
    if (c.signal.aborted) return
    items.value = (r.items || []).filter(visibleLibrary)
    total.value = r.total <= PAGE_SIZE ? items.value.length : r.total
    emptyPlaza.value = unfiltered && r.total === 0
    noteCounts(items.value, total.value)
  } catch {
    if (!c.signal.aborted) { failed.value = true; items.value = []; total.value = 0 }
  } finally {
    if (!c.signal.aborted) loading.value = false
  }
}
function syncUrl() {
  void router.replace({ query: {
    q: q.value.trim() || undefined, category: category.value || undefined,
    sort: sort.value !== 'popular' ? sort.value : undefined, page: page.value > 1 ? String(page.value) : undefined,
    view: view.value === 'grid' ? view.value : undefined,
    level: levels.value.length ? levels.value.join(',') : undefined,
  } })
}
let typing: ReturnType<typeof setTimeout> | undefined
function onSearch() { clearTimeout(typing); typing = setTimeout(() => { page.value = 1; syncUrl(); void load() }, 300) }
watch(sort, () => { page.value = 1; syncUrl(); void load() })
watch(view, syncUrl)
function onPage(p: number) { page.value = p; syncUrl(); void load() }
watch([() => auth.currentUserId, libraryRevision], () => void load(), { immediate: true })
onBeforeUnmount(() => { call?.abort(); countCall?.abort(); clearTimeout(typing) })

// Category counts for the filter row. An unfiltered first page that holds the
// whole plaza gives them for free; otherwise one quiet unfiltered read fills them.
const counts = ref<Record<string, number> | null>(null), countTotal = ref(0)
let countCall: AbortController | undefined
function tally(list: LibrarySummary[], all: number) {
  const next: Record<string, number> = {}
  for (const kb of list) { const c = kb.category && (PLAZA_CATEGORIES as readonly string[]).includes(kb.category) ? kb.category : '其他'; next[c] = (next[c] ?? 0) + 1 }
  counts.value = next; countTotal.value = all
}
function noteCounts(list: LibrarySummary[], all: number) {
  if (!q.value.trim() && !category.value) {
    if (all <= list.length) { tally(list, all); return }
    counts.value = null
    return
  }
  if (counts.value || countCall) return
  const c = countCall = new AbortController()
  bankSpace.libraries({ space: 'plaza', page_size: 200 }, c.signal)
    .then(r => {
      if (c.signal.aborted || r.total > r.items.length) return
      const included = r.items.filter(visibleLibrary)
      tally(included, included.length)
    })
    .catch(() => {})
    .finally(() => { if (countCall === c) countCall = undefined })
}
watch(() => auth.currentUserId, () => { counts.value = null; countCall?.abort(); countCall = undefined })
const countOf = (c: string) => counts.value ? (c ? counts.value[c] ?? 0 : countTotal.value) : null
const CATEGORY_ICON: Record<string, string> = { 制度规章: 'file-paste', 产品手册: 'book-open', 合规风控: 'secured', 科技运维: 'server', 培训资料: 'education', 其他: 'layers' }
type Preview = { id: string; title: string; file_name: string; updated_at: string }
const previews = ref<Record<string, Preview[] | null>>({})
const visible = computed(() => levels.value.length ? items.value.filter(kb => levels.value.includes(kb.my_level)) : items.value)
// A refresh (including page or identity changes) must abort the previous batch
// immediately, before the next list resolves. Never preload hidden rows.
watch([visible, view, loading], ([rows, layout, busy], _, onCleanup) => {
  previews.value = {}
  if (layout !== 'grid' || busy || failed.value) return
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  const queue = rows.filter(row => row.document_count && row.type === 'document' && row.my_level !== 'search_only')
  async function loadNext() {
    while (queue.length && !controller.signal.aborted) {
      const row = queue.shift()!
      try {
        const result = await listKnowledgeFiles(row.kb_id, { page: 1, page_size: 3, sort_by: 'updated_at', sort_order: 'desc' }, { signal: controller.signal })
        if (!controller.signal.aborted) previews.value[row.kb_id] = (result.data || []).slice(0, 3)
      } catch {
        if (!controller.signal.aborted) previews.value[row.kb_id] = null
      }
    }
  }
  void Promise.all(Array.from({ length: 3 }, loadNext))
})
const meta = (kb: LibrarySummary) => t('bankHome.plaza.meta', { dept: kb.owner?.department_name || kb.owner?.name || '', count: kb.document_count ?? 0 })
const filtered = computed(() => !!(q.value.trim() || category.value))
const firstUse = computed(() => emptyPlaza.value && !loading.value && !failed.value &&
  !filtered.value && !levels.value.length && !total.value)
const noMatches = computed(() => !loading.value && !failed.value && !visible.value.length &&
  (filtered.value || !!levels.value.length))
const filter = ref<InstanceType<typeof FilterPopover>>()
const activeFilters = computed(() => [category.value, ...levels.value.map(l => t('bankSpace.level.' + l))].filter(Boolean).join('、'))
function clearFilters() {
  filterModel.value = { category: '', level: [], sort: sort.value }
}
const filterGroups = computed<FilterGroup[]>(() => [
  { key: 'category', label: t('bankShare.filter.category'), type: 'single',
    options: ['', ...PLAZA_CATEGORIES].map(c => ({ value: c, label: c || t('bankHome.plaza.allCategories'), count: countOf(c) ?? undefined })) },
  { key: 'level', label: t('bankHome.plaza.pageLevel'), type: 'multi',
    options: LEVELS.filter(l => l !== 'manage' || items.value.some(kb => kb.my_level === 'manage')).map(l => ({ value: l, label: t(`bankSpace.level.${l}`),
      count: items.value.length >= total.value ? items.value.filter(kb => kb.my_level === l).length : undefined })) },
  { key: 'sort', label: t('bankShare.filter.sort'), type: 'single', required: true, neutral: true,
    options: (['popular', 'updated', 'name'] as Sort[]).map(v => ({ value: v, label: t(`bankHome.spaces.sort.${v}`) })) },
])
const filterModel = computed<FilterModel>({
  get: () => ({ category: category.value, level: levels.value, sort: sort.value }),
  set: v => {
    levels.value = (v.level as string[]) || []
    const nextCat = String(v.category || ''), nextSort = (v.sort as Sort) || 'popular'
    const reload = nextCat !== category.value
    category.value = nextCat
    if (nextSort !== sort.value) { sort.value = nextSort; return } // the sort watcher reloads
    if (reload) page.value = 1
    syncUrl()
    if (reload) void load()
  },
})
function showAll() { clearTimeout(typing); q.value = ''; category.value = ''; levels.value = []; page.value = 1; syncUrl(); void load() }

// ---- "申请发布我的知识库": pick one of my personal libraries, then open its access tab ----
const PICKER_LIMIT = 100
const picker = ref(false), pickerLoading = ref(false), pickerFailed = ref(false)
const pickerItems = ref<LibrarySummary[]>([])
const pickerTotal = ref(0), chosen = ref('')
const mine = computed(() => pickerItems.value.filter(kb => visibleLibrary(kb) && kb.my_level === 'manage'))
const eligible = (kb: LibrarySummary) => kb.share_state?.plaza !== 'pending'
const hasEligible = computed(() => mine.value.some(eligible))
const pickerComplete = computed(() => pickerTotal.value === pickerItems.value.length)
const pickerConfirmLabel = computed(() => !pickerLoading.value && !pickerFailed.value && !hasEligible.value
  ? '查看个人知识库' : t('bankHome.plaza.pickerNext'))
const pickerConfirmDisabled = computed(() => pickerLoading.value || pickerFailed.value || (hasEligible.value && !chosen.value))
const pickerEmptyText = computed(() => {
  const count = pickerItems.value.length
  if (!pickerComplete.value) return count
    ? `前 ${count} 个个人知识库中暂无可发布项目，可前往个人知识库查看其余项目。`
    : '当前列表中暂无可发布项目。'
  if (!count) return auth.hasRole('contributor')
    ? '还没有可发布的个人知识库，请先新建个人知识库。'
    : '还没有可发布的个人知识库。可联系管理员了解建库权限。'
  if (mine.value.length !== count) return '当前没有可申请发布的个人知识库。'
  return '你的个人知识库都有正在审核的批次。'
})

let pickerRequest: AbortController | undefined
let pickerOpener: HTMLElement | undefined
function restorePickerFocus() {
  if (!picker.value && pickerOpener?.isConnected) pickerOpener.focus({ preventScroll: true })
  pickerOpener = undefined
}
watch([() => auth.currentUserId, () => auth.effectiveTenantId], () => { picker.value = false })
watch(picker, open => { if (!open) pickerRequest?.abort() })
onBeforeUnmount(() => pickerRequest?.abort())

async function openPicker(event?: MouseEvent) {
  if (!picker.value && event?.currentTarget && event.currentTarget instanceof HTMLElement) pickerOpener = event.currentTarget
  pickerRequest?.abort()
  const request = pickerRequest = new AbortController()
  picker.value = true
  chosen.value = ''
  pickerLoading.value = true
  pickerFailed.value = false
  pickerItems.value = []
  try {
    const result = await bankSpace.libraries({ space: 'personal', sort: 'updated', page_size: PICKER_LIMIT }, request.signal)
    if (request.signal.aborted) return
    pickerItems.value = result.items || []
    pickerTotal.value = result.total
  } catch {
    if (!request.signal.aborted) pickerFailed.value = true
  } finally {
    if (!request.signal.aborted) pickerLoading.value = false
  }
}

function onPickerConfirm() {
  if (pickerConfirmDisabled.value) return
  picker.value = false
  if (hasEligible.value) {
    void router.push({ name: 'knowledgeBaseDetail', params: { kbId: chosen.value }, query: { tab: 'access' } })
  } else {
    void router.push({ name: 'spaceLibraries', params: { space: 'personal' } })
  }
}
</script>

<template>
  <main class="plaza" aria-labelledby="plaza-title">
    <div class="plaza__inner">
      <header class="plaza__head">
        <h1 id="plaza-title" class="plaza__title">
          {{ t('bankHome.plaza.title') }}
          <small v-if="!loading && !failed && total" class="plaza__count">
            {{ levels.length ? t('bankHome.plaza.pageCount', { count: visible.length }) : total }}
          </small>
        </h1>
        <t-button v-if="!firstUse" class="plaza__apply" :theme="noMatches || failed ? 'default' : 'primary'"
          :title="t('bankHome.plaza.apply')" :aria-label="t('bankHome.plaza.apply')" @click="openPicker">
          <template #icon><KxzIcon name="upload" size="16px" /></template>{{ t('bankShare.plazaPage.apply') }}
        </t-button>
      </header>

      <div v-if="!firstUse" class="plaza__actions">
        <button class="plaza__sort" type="button" aria-haspopup="dialog"
          :aria-label="t('bankHome.spaces.sortLabel') + '：' + t('bankHome.spaces.sort.' + sort)" @click="filter?.show()">
          <KxzIcon name="arrow-up-down-1" size="16px" />
          {{ t('bankHome.spaces.sort.' + sort) }}
          <KxzIcon name="chevron-down" size="14px" />
        </button>
        <button v-if="activeFilters" type="button" class="plaza__summary" @click="clearFilters"
          :aria-label="t('bankHome.plaza.clearFilters') + '：' + activeFilters" :title="activeFilters">
          <span>{{ activeFilters }}</span><KxzIcon name="close" size="14px" />
        </button>
        <ListSearch v-model="q" class="plaza__search" :placeholder="t('bankHome.plaza.searchPlaceholder')" @update:model-value="onSearch" />
        <FilterPopover ref="filter" v-model="filterModel" variant="plaza" :groups="filterGroups" :defaults="{ category: '', sort: 'popular' }" />
        <LibraryViewSwitch v-model="view" />
      </div>

      <div v-if="loading && view === 'list'" class="plaza__table" role="status" :aria-label="t('bankAdmin.common.loading')">
        <div v-for="n in 5" :key="n" class="plaza__sk-row" aria-hidden="true">
          <span class="app-skeleton plaza__glyph" /><span class="app-skeleton sk-line" />
        </div>
      </div>
      <ul v-else-if="loading" class="grid" aria-hidden="true">
        <li v-for="n in 6" :key="n" class="card card--skeleton">
          <span class="app-skeleton sk-icon" /><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--long" /><span class="app-skeleton sk-line sk-line--short" />
        </li>
      </ul>
      <EmptyState v-else-if="failed" class="empty" role="alert" icon="error-circle" :title="t('bankHome.state.loadFailed')">
        <t-button variant="outline" @click="load">{{ t('bankHome.state.retry') }}</t-button>
      </EmptyState>
      <section v-else-if="firstUse" class="empty empty--first">
        <ShelfIllustration />
        <h2>{{ t('bankShare.plazaPage.empty') }}</h2>
        <p>{{ t('bankHome.plaza.applyCardDesc') }}</p>
        <t-button class="plaza__apply" theme="primary" @click="openPicker">
          <template #icon><KxzIcon name="upload" size="16px" /></template>{{ t('bankHome.plaza.apply') }}
        </t-button>
      </section>
      <section v-else-if="!visible.length" class="empty" role="status">
        <ShelfIllustration search />
        <h2>{{ q.trim() ? t('bankShare.list.emptySearch') : category ? t('bankShare.plazaPage.emptyCategory', { name: category }) : levels.length ? t('bankShare.filter.empty') : t('bankShare.plazaPage.empty') }}</h2>
        <p v-if="q.trim()">{{ t('bankHome.spaces.emptySearchHint') }}</p>
        <t-button v-if="noMatches" theme="primary" @click="showAll">{{ t('bankHome.plaza.showAll') }}</t-button>
      </section>
      <div v-else-if="view === 'list'" class="plaza__table" role="table" :aria-label="t('bankHome.plaza.title')">
        <div class="p-row p-row--head" role="row">
          <span role="columnheader">{{ t('bankHome.spaces.columns.name') }}</span>
          <span class="p-cat" role="columnheader">{{ t('bankShare.filter.category') }}</span>
          <span role="columnheader">{{ t('bankHome.spaces.columns.level') }}</span>
          <span class="p-num" role="columnheader">{{ t('bankHome.spaces.columns.documents') }}</span>
          <span class="p-time" role="columnheader">{{ t('bankHome.spaces.columns.updated') }}</span>
        </div>
        <div role="rowgroup">
          <div v-for="kb in visible" :key="kb.kb_id" class="p-row p-row--data" role="row">
            <div class="p-name" role="cell">
              <span class="plaza__glyph" aria-hidden="true"><KxzIcon :name="CATEGORY_ICON[kb.category || ''] || 'book-open'" size="18px" /></span>
              <div class="p-name__text">
                <RouterLink class="p-title" :title="kb.name" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">{{ kb.name }}</RouterLink>
                <small v-if="kb.description" class="p-desc" :title="kb.description">{{ kb.description }}</small>
                <small v-else-if="kb.owner?.department_name || kb.owner?.name" class="p-desc">{{ kb.owner?.department_name || kb.owner?.name }}</small>
                <small class="p-compact">{{ kb.category || '其他' }} · {{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }} · {{ formatUpdated(kb.updated_at, t) }}</small>
              </div>
            </div>
            <span class="p-cat" role="cell"><span class="card__cat">{{ kb.category || '其他' }}</span></span>
            <span class="p-status" role="cell">
              <AccessLevelTag :level="kb.my_level" exact hint />
              <small v-if="kb.classified" class="classified">按文档定级</small>
            </span>
            <span class="p-num" role="cell">{{ kb.document_count ?? 0 }}</span>
            <time class="p-time" role="cell" :datetime="kb.updated_at">{{ formatUpdated(kb.updated_at, t) }}</time>
          </div>
        </div>
      </div>
      <ul v-else class="grid">
        <li v-for="kb in visible" :key="kb.kb_id" class="card">
          <RouterLink class="card__main" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">
            <span class="card__top">
              <span class="plaza__glyph" aria-hidden="true"><KxzIcon :name="CATEGORY_ICON[kb.category || ''] || 'book-open'" size="18px" /></span>
              <strong class="card__title" :title="kb.name">{{ kb.name }}</strong>
              <KxzIcon name="arrow-right" size="16px" />
            </span>
            <span class="card__meta">{{ meta(kb) }} · {{ formatUpdated(kb.updated_at, t) }}更新</span>
          </RouterLink>
          <div v-if="previews[kb.kb_id]?.length" class="preview">
            <RouterLink v-for="file in previews[kb.kb_id]" :key="file.id" :to="{name:'knowledgeBaseDetail',params:{kbId:kb.kb_id},query:{knowledge_id:file.id}}">
              <span>{{ file.title || file.file_name }}</span><time>{{ formatUpdated(file.updated_at, t) }}</time>
            </RouterLink>
          </div>
          <div v-else class="card__desc">
            <template v-if="kb.my_level === 'search_only'">
              <KxzIcon name="lock-on" size="16px" /> {{ t('bankShare.plazaPage.searchOnly') }}
            </template>
            <template v-else-if="previews[kb.kb_id] === null">预览暂不可用，打开知识库查看</template>
            <template v-else>{{ kb.description }}</template>
          </div>
          <div class="card__foot">
            <AccessLevelTag :level="kb.my_level" exact hint />
            <small v-if="kb.classified" class="classified">按文档定级</small>
            <span class="card__cat">{{ kb.category || '其他' }}</span>
          </div>
        </li>
      </ul>

      <t-pagination v-if="!loading && !failed && total > PAGE_SIZE" class="plaza__pager" :total="total" :current="page"
        :page-size="PAGE_SIZE" :show-page-size="false" size="small" @current-change="onPage" />
    </div>

    <t-dialog class="plaza-picker-context" attach="body" placement="center" role="dialog" aria-modal="true" :aria-label="t('bankHome.plaza.pickerTitle')" v-model:visible="picker" :header="t('bankHome.plaza.pickerTitle')" width="min(520px, 94vw)"
      dialog-class-name="plaza-picker" @closed="restorePickerFocus"
      :confirm-btn="{ content: pickerConfirmLabel, disabled: pickerConfirmDisabled }" :cancel-btn="{ content: t('bankHome.plaza.pickerCancel') }"
      @confirm="onPickerConfirm">
      <p class="picker__desc">{{ t('bankHome.plaza.pickerDesc') }}</p>
      <t-skeleton v-if="pickerLoading" :row-col="[1, 1, 1]" animation="flashed" />
      <div v-else-if="pickerFailed" class="picker__state" role="alert">
        <span>{{ t('bankHome.state.loadFailed') }}</span>
        <t-button variant="text" size="small" @click="openPicker">{{ t('bankHome.state.retry') }}</t-button>
      </div>
      <p v-else-if="!hasEligible" class="picker__state">{{ pickerEmptyText }}</p>
      <t-radio-group v-else v-model="chosen" class="picker__list">
        <t-radio v-for="kb in mine" :key="kb.kb_id" :value="kb.kb_id" :disabled="!eligible(kb)" class="picker__item" :class="{ selected: chosen === kb.kb_id }">
          <span class="picker__name">{{ kb.name }}</span>
          <small v-if="!eligible(kb)">{{ t('bankHome.plaza.pickerState.pending') }}</small>
          <small v-else-if="kb.share_state?.plaza === 'published'">{{ t('bankShare.dialog.append') }}</small>
          <small v-else>{{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }}</small>
        </t-radio>
      </t-radio-group>
    </t-dialog>
  </main>
</template>

<style scoped>
.plaza {
  flex: 1;
  min-height: 0;
  min-width: 0;
  overflow: auto;
  scroll-padding-top: 44px;
  background: var(--kx-bg);
  color: var(--kx-ink);
  font: 400 var(--app-text-base)/22px var(--kx-font);
}
.plaza__inner { max-width: 1248px; margin: 0 auto; padding: 32px; box-sizing: border-box; }
.plaza__head, .plaza__actions { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.plaza__head { justify-content: space-between; }
.plaza__title { display: flex; align-items: baseline; gap: 12px; margin: 0; font: 600 var(--app-text-4xl)/32px var(--kx-font); }
.plaza__count { color: var(--kx-sub); font: 500 var(--app-text-base)/20px var(--kx-font); font-variant-numeric: tabular-nums; }
.plaza .plaza__apply { height: 36px; padding-inline: 12px; border-radius: var(--app-radius-lg); transition: transform var(--app-motion-instant) var(--kx-ease); }
.plaza .plaza__apply.t-button--theme-primary { color: var(--kx-paper); background: var(--kx-ink); border-color: var(--kx-ink); }
.plaza .plaza__apply.t-button--theme-default { color: var(--kx-ink); background: var(--kx-paper); border-color: var(--kx-edge); }
@media (hover: hover) and (pointer: fine) {
  .plaza .plaza__apply:hover { transform: translateY(-1px); }
}
.plaza .plaza__apply:active { transform: translateY(1px) scale(.985); transition-duration: var(--app-motion-press); }
.plaza__actions { margin: 16px 0 12px; }
.plaza .plaza__actions .library-view :deep(button.app-icon-button[aria-pressed=true]) {
  border-radius: var(--app-radius-segment);
  box-shadow: 0 1px 2px #10140b17;
}
.plaza__sort, .plaza__summary {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: 32px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--kx-sub);
  cursor: pointer;
  padding-inline: 8px;
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  transition: background-color var(--app-motion-instant) var(--kx-ease);
}
.plaza__sort { padding-inline-start: 0; }
.plaza__sort:hover { background: var(--kx-hover); }
.plaza__summary {
  min-height: 28px;
  min-width: 0;
  max-width: 100%;
  background: var(--kx-on);
  color: var(--kx-jade);
  border-radius: var(--app-radius-lg);
  font: 500 var(--app-text-xs)/18px var(--kx-font);
}
.plaza__summary span { text-overflow: ellipsis; overflow: hidden; white-space: nowrap; }
.plaza .plaza__search {
  margin-left: auto;
  width: 256px;
  height: 36px;
  padding-inline: 12px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-lg);
}
.plaza .plaza__search :deep(input) { font: 400 var(--app-text-base)/22px var(--kx-font); }
.plaza .plaza__search:focus-within { border-color: var(--kx-key); box-shadow: 0 0 0 3px #285ca820; }
:global([theme-mode=dark] .plaza .plaza__search:focus-within) { box-shadow: 0 0 0 3px #9dbdff38; }
.plaza :is(button, a):focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.empty {
  display: flex;
  align-items: center;
  justify-content: center;
  flex-direction: column;
  min-height: min(62vh,560px);
  text-align: center;
}
.empty h2 { margin: 16px 0 0; font: 600 var(--app-text-lg)/24px var(--kx-font); }
.empty p { margin: 8px 0 0; color: var(--kx-sub); max-width: 30em; }
.empty .t-button { margin-top: 20px; }
.plaza__table, .card { background: var(--kx-paper); border: 1px solid var(--kx-line); border-radius: var(--app-radius-xl); }
.p-row {
  display: grid;
  grid-template-columns: minmax(0,1fr) minmax(84px,14%) minmax(156px,20%) 56px 96px;
  align-items: center;
  gap: 12px;
  min-height: 68px;
  padding: 10px 16px;
  box-sizing: border-box;
}
.p-row--head {
  position: sticky;
  top: 0;
  z-index: 1;
  min-height: 36px;
  padding-block: 0;
  border-radius: var(--app-radius-xl) var(--app-radius-xl) 0 0;
  background: var(--kx-paper);
  color: var(--kx-note);
  font: 500 var(--app-text-xs)/18px var(--kx-font);
}
.p-row--data { position: relative; border-top: 1px solid var(--kx-line); transition: background-color var(--app-motion-instant) var(--kx-ease); }
.p-row--data:last-child { border-radius: 0 0 var(--app-radius-xl) var(--app-radius-xl); }
.p-row--data:hover { background: var(--kx-hover); }
.p-name { display: flex; align-items: center; gap: 12px; min-width: 0; }
.p-name__text { display: grid; gap: 2px; min-width: 0; }
.p-title { justify-self: start; max-width: 100%; color: var(--kx-ink); font-weight: 500; text-decoration: none; overflow-wrap: anywhere; }
.p-title::after { content: ''; position: absolute; inset: 0; }
.plaza .p-title:focus-visible { outline: none; }
.p-title:focus-visible::after { outline: 2px solid var(--kx-key); outline-offset: -2px; }
.p-name small, .card__desc, .preview, .card__meta {
  color: var(--kx-sub);
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  overflow-wrap: anywhere;
}
.p-name small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.p-compact { display: none; }
.p-status, .card__foot { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.classified, .card__cat { font: 400 var(--app-text-xs)/18px var(--kx-font); color: var(--kx-note); }
.p-num, .p-time { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
.p-row--data :is(.p-num, .p-time) { color: var(--kx-sub); font-size: var(--app-text-sm); }
.plaza__glyph {
  box-sizing: border-box;
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  border: 1px solid var(--kx-line);
  border-radius: var(--app-radius-lg);
  color: var(--kx-jade);
}
.plaza__sk-row { display: flex; align-items: center; gap: 12px; min-height: 68px; padding-inline: 16px; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%,300px),1fr)); gap: 16px; margin: 0; padding: 0; list-style: none; }
.card { display: flex; flex-direction: column; min-width: 0; padding: 16px; }
.card--skeleton { display: grid; gap: 8px; align-content: start; min-height: 228px; }
.sk-icon { width: 32px; height: 32px; border-radius: var(--app-radius-lg); }
.sk-line { width: 44%; height: 12px; border-radius: var(--app-radius-sm); }
.sk-line--long { width: 80%; }
.sk-line--short { width: 36%; }
.card__main { display: grid; gap: 8px; min-width: 0; color: inherit; text-decoration: none; }
.card__top { display: flex; align-items: center; gap: 8px; min-width: 0; }
.card__top > .t-icon { margin-left: auto; flex: none; color: var(--kx-sub); }
.card__title { min-width: 0; font: 600 var(--app-text-label)/22px var(--kx-font); overflow-wrap: anywhere; }
.card__desc, .preview { box-sizing: border-box; min-height: 104px; padding-block: 10px; }
.card__desc :deep(svg) { vertical-align: middle; }
.card__foot { margin-top: auto; border-top: 1px solid var(--kx-line); padding-top: 12px; }
.card__cat { display: inline-flex; padding: 2px 6px; border-radius: var(--app-radius-xs); background: var(--kx-side); }
.card__foot .card__cat { margin-left: auto; }
.preview a {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 28px;
  text-decoration: none;
  color: inherit;
}
.preview a span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.preview time { margin-left: auto; flex: none; color: var(--kx-note); font-size: var(--app-text-xs); font-variant-numeric: tabular-nums; }
.preview a, .card__title { transition: color var(--app-motion-instant) var(--kx-ease); }
.preview a:hover, .card__main:hover .card__title { color: var(--kx-jade); text-decoration: underline; text-underline-offset: 3px; }
.plaza__pager { justify-content: flex-end; margin-top: 16px; }
.plaza__pager :deep(.t-pagination__number) { min-width: 32px; height: 32px; border-radius: var(--app-radius-sm); }
.picker__desc { margin: 12px 0 16px; color: var(--kx-sub); font-size: var(--app-text-base); line-height: 22px; }
.picker__state { margin: 8px 0; color: var(--kx-sub); }
.picker__list { display: grid; max-height: 320px; overflow: auto; width: 100%; border: 1px solid var(--kx-line); border-radius: var(--app-radius-lg); }
.picker__list .picker__item { display: flex; align-items: center; min-height: 48px; padding: 0 12px; gap: 12px; margin: 0; }
.picker__item:hover { background: var(--kx-hover); }
.picker__item.selected { background: var(--kx-on); }
.picker__item :deep(.t-radio__input) { width: 16px; height: 16px; box-sizing: border-box; }
.picker__item :deep(.t-radio__label) { min-width: 0; flex: 1; display: flex; align-items: baseline; gap: 12px; margin: 0; }
.picker__name { min-width: 0; flex: 1; font-weight: 500; white-space: normal; overflow-wrap: anywhere; }
.picker__item small { flex: none; color: var(--kx-sub); font: 400 var(--app-text-sm)/20px var(--kx-font); font-variant-numeric: tabular-nums; }
@media (max-width: 1180px) { .plaza__inner { padding: 24px; } }
@media (max-width: 1023px) {
  .plaza__inner { padding-inline: 16px; }
  .plaza__actions { display: grid; grid-template-columns: auto minmax(0, 1fr) auto auto; }
  .plaza__summary { order: 1; grid-column: 1 / -1; justify-self: start; }
  .plaza .plaza__search { width: min(256px, 100%); }
  .p-row { grid-template-columns: minmax(0,1fr) auto; }
  .p-num, .p-time, .p-cat { display: none; }
  .p-compact { display: block; }
  .p-status { flex-direction: column; align-items: flex-start; gap: 2px; }
}
@media (max-width: 720px) {
  .plaza__actions { grid-template-columns: minmax(0,1fr) auto auto; }
  .plaza__sort { padding-inline: 0; gap: 4px; }
  .plaza .plaza__search { width: 100%; grid-column: 1 / -1; grid-row: 1; }
  .plaza__title { font-size: var(--app-text-2xl); }
  .p-row { padding-inline: 8px; }
  .p-name { gap: 6px; }
}
@media (max-width: 720px), (pointer: coarse) {
  .plaza .library-view { padding-block: 1px; }
  .plaza .plaza__search, .plaza .plaza__apply, .plaza__sort, .plaza__summary, .preview a { min-height: 44px; }
}
</style>

<style>
.plaza-picker-context .t-dialog__mask { background: #17191452; }
.plaza-picker-context .t-dialog__position.t-dialog--center > .t-dialog.plaza-picker {
  --dialog-in-y: 6px;
  max-height: calc(100vh - 32px);
  padding: 24px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-overlay);
}
.plaza-picker .t-dialog__header { font: 600 var(--app-text-2xl)/28px var(--kx-font); }
.plaza-picker .t-dialog__body { padding: 0; }
.plaza-picker .t-dialog__footer { padding-top: 24px; }
.plaza-picker .t-dialog__footer > div { display: flex; justify-content: flex-end; gap: 8px; }
.plaza-picker .t-dialog__footer .t-button { margin: 0; }
</style>
