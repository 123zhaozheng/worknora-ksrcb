<script setup lang="ts">
// Shared knowledge plaza (contract §1.1 / §3.3, mockup 07_plaza).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { bankSpace, PLAZA_CATEGORIES, type AccessLevel, type LibraryQuery, type LibrarySummary } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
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
const filterGroups = computed<FilterGroup[]>(() => [
  { key: 'category', label: t('bankShare.filter.category'), type: 'single',
    options: ['', ...PLAZA_CATEGORIES].map(c => ({ value: c, label: c || t('bankHome.plaza.allCategories'), count: countOf(c) ?? undefined })) },
  { key: 'level', label: t('bankShare.filter.level'), type: 'multi',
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
const eligible = (kb: LibrarySummary) => kb.share_state?.plaza !== 'published' && kb.share_state?.plaza !== 'pending'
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
  return '你的个人知识库都已发布或正在审核中。'
})

let pickerRequest: AbortController | undefined
watch([() => auth.currentUserId, () => auth.effectiveTenantId], () => { picker.value = false })
watch(picker, open => { if (!open) pickerRequest?.abort() })
onBeforeUnmount(() => pickerRequest?.abort())

async function openPicker() {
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
        <h1 id="plaza-title" class="plaza__title">{{ t('bankHome.plaza.title') }}<span v-if="!loading && !failed && total" class="plaza__count" :aria-label="t('bankHome.spaces.total', { count: levels.length ? visible.length : total })">{{ levels.length ? visible.length : total }}</span></h1>
        <div v-if="!firstUse" class="plaza__actions">
          <ListSearch v-model="q" class="plaza__search" :placeholder="t('bankHome.plaza.searchPlaceholder')" @update:model-value="onSearch" />
          <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ category: '', sort: 'popular' }" />
          <LibraryViewSwitch v-model="view" />
          <t-button class="plaza__apply" :theme="noMatches || failed ? 'default' : 'primary'" :title="t('bankHome.plaza.apply')" :aria-label="t('bankHome.plaza.apply')" @click="openPicker">
            <template #icon><KxzIcon name="upload" /></template><span class="plaza__apply-label">{{ t('bankShare.plazaPage.apply') }}</span>
          </t-button>
        </div>
      </header>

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
      <EmptyState v-else-if="firstUse" class="empty empty--first" icon="plaza"
        :title="t('bankShare.plazaPage.empty')" :description="t('bankHome.plaza.applyCardDesc')">
        <t-button class="plaza__apply" theme="primary" @click="openPicker">
          <template #icon><KxzIcon name="upload" /></template>{{ t('bankHome.plaza.apply') }}
        </t-button>
      </EmptyState>
      <EmptyState v-else-if="!visible.length" class="empty"
        :icon="q.trim() ? 'search' : category ? CATEGORY_ICON[category] || 'layers' : levels.length ? 'filter' : 'plaza'"
        :title="q.trim() ? t('bankShare.list.emptySearch') : category ? t('bankShare.plazaPage.emptyCategory', { name: category }) : levels.length ? t('bankShare.filter.empty') : t('bankShare.plazaPage.empty')">
        <t-button v-if="noMatches" theme="primary" @click="showAll">{{ t('bankHome.plaza.showAll') }}</t-button>
      </EmptyState>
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
              <span class="plaza__glyph" aria-hidden="true"><KxzIcon :name="CATEGORY_ICON[kb.category || ''] || 'book-open'" size="16px" /></span>
              <div class="p-name__text">
                <RouterLink class="p-title" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">{{ kb.name }}</RouterLink>
                <small v-if="kb.description" class="p-desc" :title="kb.description">{{ kb.description }}</small>
                <small v-else-if="kb.owner?.department_name || kb.owner?.name" class="p-desc">{{ kb.owner?.department_name || kb.owner?.name }}</small>
                <small class="p-compact">{{ kb.category || '其他' }} · {{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }} · {{ formatUpdated(kb.updated_at, t) }}</small>
              </div>
            </div>
            <span class="p-cat" role="cell"><span class="card__cat">{{ kb.category || '其他' }}</span></span>
            <span class="p-status" role="cell">
              <AccessLevelTag :level="kb.my_level" hint />
              <StatusBadge v-if="kb.classified" label="按文档定级" tone="idle" />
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
              <span class="plaza__glyph" aria-hidden="true"><KxzIcon :name="CATEGORY_ICON[kb.category || ''] || 'book-open'" size="16px" /></span>
              <strong class="card__title" :title="kb.name">{{ kb.name }}</strong>
              <KxzIcon name="arrow-right" size="14px" />
            </span>
            <span class="card__meta">{{ meta(kb) }} · {{ formatUpdated(kb.updated_at, t) }}更新</span>
          </RouterLink>
          <div v-if="previews[kb.kb_id]?.length" class="preview">
            <RouterLink v-for="file in previews[kb.kb_id]" :key="file.id" :to="{name:'knowledgeBaseDetail',params:{kbId:kb.kb_id},query:{knowledge_id:file.id}}">
              <span>{{ file.title || file.file_name }}</span><time>{{ formatUpdated(file.updated_at, t) }}</time>
            </RouterLink>
          </div>
          <div v-else-if="kb.my_level === 'search_only' || previews[kb.kb_id] === null || kb.description" class="card__desc">{{ kb.my_level === 'search_only' ? t('bankShare.plazaPage.searchOnly') : previews[kb.kb_id] === null ? '预览暂不可用，打开知识库查看' : kb.description }}</div>
          <div class="card__foot">
            <AccessLevelTag :level="kb.my_level" hint />
            <StatusBadge v-if="kb.classified" label="按文档定级" />
            <span class="card__cat">{{ kb.category || '其他' }}</span>
          </div>
        </li>
      </ul>

      <t-pagination v-if="!loading && !failed && total > PAGE_SIZE" class="plaza__pager" :total="total" :current="page"
        :page-size="PAGE_SIZE" :show-page-size="false" size="small" @current-change="onPage" />
    </div>

    <t-dialog attach="body" placement="center" role="dialog" aria-modal="true" :aria-label="t('bankHome.plaza.pickerTitle')" v-model:visible="picker" :header="t('bankHome.plaza.pickerTitle')" width="min(var(--app-dialog-md), 94vw)"
      :confirm-btn="{ content: pickerConfirmLabel, disabled: pickerConfirmDisabled }" :cancel-btn="{ content: t('bankHome.plaza.pickerCancel') }"
      @confirm="onPickerConfirm">
      <p class="picker__desc">{{ t('bankShare.dialog.modes.plaza.caption') }}</p>
      <t-skeleton v-if="pickerLoading" :row-col="[1, 1, 1]" animation="flashed" />
      <div v-else-if="pickerFailed" class="picker__state" role="alert">
        <span>{{ t('bankHome.state.loadFailed') }}</span>
        <t-button variant="text" size="small" @click="openPicker">{{ t('bankHome.state.retry') }}</t-button>
      </div>
      <p v-else-if="!hasEligible" class="picker__state">{{ pickerEmptyText }}</p>
      <t-radio-group v-else v-model="chosen" class="picker__list">
        <t-radio v-for="kb in mine" :key="kb.kb_id" :value="kb.kb_id" :disabled="!eligible(kb)" class="picker__item">
          <span class="picker__name">{{ kb.name }}</span>
          <small v-if="!eligible(kb)">{{ t(`bankHome.plaza.pickerState.${kb.share_state.plaza === 'published' ? 'published' : 'pending'}`) }}</small>
          <small v-else>{{ t('bankHome.spaces.documents', { count: kb.document_count ?? 0 }) }}</small>
        </t-radio>
      </t-radio-group>
    </t-dialog>
  </main>
</template>

<style scoped>
.plaza{box-sizing:border-box;flex:1;min-height:0;min-width:0;overflow:auto;scroll-padding-top:44px;padding:0 var(--app-page-pad) 24px;background:var(--app-bg);color:var(--app-ink)}
.plaza__inner{max-width:1200px;margin:0 auto;container:plaza-space / inline-size}
.plaza__head{padding-top:24px;display:flex;align-items:center;justify-content:space-between;gap:12px 16px;flex-wrap:wrap;margin-bottom:16px}
.plaza__title{display:flex;align-items:baseline;gap:8px;min-width:0;margin:0;font-size:var(--app-page-title);font-weight:600;line-height:28px}
.plaza__count{color:var(--app-ink-2);font-size:var(--app-text-sm);font-weight:500;font-variant-numeric:tabular-nums}
.plaza__actions{display:flex;align-items:center;gap:8px;min-width:0;max-width:100%}
.plaza__apply{flex:none}
.empty{padding-block:48px}
.empty :deep(.wk-empty-state__icon){inline-size:var(--app-space-8);block-size:var(--app-space-8);font-size:var(--app-space-8)}
.empty :deep(.wk-empty-state__title){font-size:var(--app-text-lg)}
.empty--first :deep(.wk-empty-state__desc){max-inline-size:30em}
.plaza__table{background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg)}
.p-row{display:grid;grid-template-columns:minmax(0,1fr) minmax(84px,14%) minmax(144px,20%) 56px 96px;align-items:center;gap:12px;min-height:56px;padding:8px 12px;box-sizing:border-box;border-bottom:1px solid var(--app-line)}
.p-row--head{position:sticky;top:0;z-index:1;min-height:36px;padding-block:0;color:var(--app-ink-2);background:var(--app-sidebar);font-size:var(--app-text-sm);font-weight:500}
.p-row--data:last-child{border-bottom:0}
.p-row--data:hover{background:var(--app-hover)}
.p-name{display:flex;align-items:center;gap:8px;min-width:0}
.p-name__text{display:grid;gap:4px;min-width:0}
.p-title{justify-self:start;max-width:100%;color:var(--app-ink);font-size:var(--app-text-base);font-weight:500;line-height:22px;text-decoration:none;overflow-wrap:anywhere}
.p-title:hover{text-decoration:underline;text-underline-offset:3px}
.p-name small{color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.p-compact{display:none}
.p-status{display:flex;align-items:center;gap:4px;flex-wrap:wrap}
.p-num,.p-time{text-align:right;color:var(--app-ink-2);font-size:var(--app-text-sm);font-variant-numeric:tabular-nums;white-space:nowrap}
.plaza__glyph{display:grid;place-items:center;flex:none;width:28px;height:28px;border-radius:var(--app-radius-sm);background:var(--app-sidebar);color:var(--app-ink-2)}
.plaza__sk-row{display:flex;align-items:center;gap:12px;min-height:56px;padding:0 12px;border-bottom:1px solid var(--app-line)}
.plaza__sk-row:last-child{border-bottom:0}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,260px),1fr));gap:12px;margin:0;padding:0;list-style:none;align-items:stretch}
.card{display:flex;flex-direction:column;min-width:0;background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg)}
.card:hover,.card:focus-within{border-color:var(--app-line-strong)}
.card--skeleton{display:grid;gap:8px;align-content:start;min-height:152px;padding:16px;box-sizing:border-box}
.sk-icon{display:block;width:36px;height:36px;border-radius:var(--app-radius-lg);margin-bottom:4px}
.sk-line{display:block;width:44%;height:12px}
.sk-line--long{width:80%}
.sk-line--short{width:36%;height:8px}
.card__main{display:grid;gap:8px;min-width:0;padding:16px 16px 8px;color:inherit;text-decoration:none}
.card__top{display:flex;align-items:center;gap:8px;min-width:0}
.card__top > .t-icon{margin-left:auto;flex:none;color:var(--app-ink-2)}
.card__title{min-width:0;font-size:var(--app-text-label, 15px);font-weight:600;line-height:22px;overflow-wrap:anywhere}
.card__desc,.preview{padding:0 16px 8px;font-size:var(--app-text-sm);line-height:20px;color:var(--app-ink-2)}
.preview a{display:flex;gap:8px;align-items:baseline;min-height:28px;color:inherit;text-decoration:none}
.preview a:hover{color:var(--app-ink);text-decoration:underline;text-underline-offset:3px}
.preview time{margin-left:auto;white-space:nowrap;font-variant-numeric:tabular-nums}
.preview span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.card__desc{overflow-wrap:anywhere}
.card__meta{color:var(--app-ink-2);font-size:var(--app-text-xs);line-height:18px;overflow-wrap:anywhere;font-variant-numeric:tabular-nums}
.card__foot{margin-top:auto;display:flex;flex-wrap:wrap;align-items:center;gap:4px;min-height:40px;padding:4px 16px 8px;box-sizing:border-box}
.card__cat{display:inline-flex;padding:2px 6px;border-radius:var(--app-radius-xs);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-xs);line-height:18px}
.card__foot .card__cat{margin-left:auto}
.plaza__pager{margin-top:16px}
.picker__desc{margin:0 0 12px;color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px}
.picker__state{margin:8px 0;color:var(--app-ink-2)}
.picker__list{display:grid;gap:4px;max-height:320px;overflow:auto;width:100%}
.picker__item{display:flex;align-items:center;min-height:40px;padding:4px 8px;border-radius:var(--app-radius-sm)}
.picker__item:hover{background:var(--app-hover)}
.picker__item :deep(.t-radio__label){min-width:0;flex:1;display:flex;align-items:baseline;gap:12px}
.picker__name{min-width:0;flex:1;font-weight:500;white-space:normal;overflow-wrap:anywhere}
.picker__item small{flex:none;color:var(--app-ink-2);font-size:var(--app-text-sm);font-variant-numeric:tabular-nums}
.plaza :is(a,button):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
@container plaza-space (max-width:680px){
  .p-row{grid-template-columns:minmax(0,1fr) auto;gap:8px}
  .p-cat,.p-num,.p-time,.p-desc{display:none}
  .p-compact{display:block}
}
@media(max-width:720px){
  .plaza{padding:0 16px 16px;scroll-padding-top:8px}
  .plaza__head{padding-top:16px}
  .plaza__actions{flex:1 1 100%;--app-control-h:44px;flex-wrap:wrap}
  .plaza__search{flex:1 1 100%;width:auto}
  .plaza__apply{height:44px}
  .p-row--head{display:none}
  .p-row--data{grid-template-columns:minmax(0,1fr)}
  .p-status{padding-left:36px}
}
</style>
