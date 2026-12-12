<script setup lang="ts">
// Shared knowledge plaza (contract §1.1 / §3.3, mockup 07_plaza).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { bankSpace, PLAZA_CATEGORIES, type AccessLevel, type LibraryQuery, type LibrarySummary } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ClassificationBadge from '@/components/bank/ClassificationBadge.vue'
import WaterTown from '@/components/bank/WaterTown.vue'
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
const LEVELS: AccessLevel[] = ['search_only', 'read', 'download', 'edit', 'manage']
// Level narrows the loaded page in the browser (the list API has no level filter).
const levels = ref<string[]>(String(route.query.level || '').split(',').filter(x => (LEVELS as string[]).includes(x)))

const items = ref<LibrarySummary[]>([]), total = ref(0), loading = ref(true), failed = ref(false)
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    const r = await bankSpace.libraries({ space: 'plaza', q: q.value.trim() || undefined, category: category.value || undefined, sort: sort.value, page: page.value, page_size: PAGE_SIZE }, c.signal)
    if (c.signal.aborted) return
    items.value = (r.items || []).filter(visibleLibrary)
    total.value = r.total <= PAGE_SIZE ? items.value.length : r.total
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
    level: levels.value.length ? levels.value.join(',') : undefined,
  } })
}
let typing: ReturnType<typeof setTimeout> | undefined
function onSearch() { clearTimeout(typing); typing = setTimeout(() => { page.value = 1; syncUrl(); void load() }, 300) }
watch(sort, () => { page.value = 1; syncUrl(); void load() })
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
watch(items, (rows, _, onCleanup) => {
  previews.value = {}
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
const firstPaint = ref(true)
watch(loading, (now, before) => { if (before && !now) setTimeout(() => { firstPaint.value = false }, 600) })
const meta = (kb: LibrarySummary) => t('bankHome.plaza.meta', { dept: kb.owner?.department_name || kb.owner?.name || '', count: kb.document_count ?? 0 })
const filtered = computed(() => !!(q.value.trim() || category.value))
const visible = computed(() => levels.value.length ? items.value.filter(kb => levels.value.includes(kb.my_level)) : items.value)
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
function showAll() { q.value = ''; category.value = ''; levels.value = []; page.value = 1; syncUrl(); void load() }

// ---- "申请发布我的知识库": pick one of my personal libraries, then open its access tab ----
const picker = ref(false), pickerLoading = ref(false), pickerFailed = ref(false)
const mine = ref<LibrarySummary[]>([]), chosen = ref('')
async function openPicker() {
  picker.value = true; chosen.value = ''; pickerLoading.value = true; pickerFailed.value = false
  try {
    const r = await bankSpace.libraries({ space: 'personal', sort: 'updated', page_size: 100 })
    mine.value = (r.items || []).filter(kb => visibleLibrary(kb) && kb.my_level === 'manage')
  } catch {
    pickerFailed.value = true; mine.value = []
  } finally {
    pickerLoading.value = false
  }
}
const eligible = (kb: LibrarySummary) => kb.share_state?.plaza !== 'published' && kb.share_state?.plaza !== 'pending'
function next() {
  if (!chosen.value) return
  picker.value = false
  void router.push({ name: 'knowledgeBaseDetail', params: { kbId: chosen.value }, query: { tab: 'access' } })
}
</script>

<template>
  <main class="plaza" aria-labelledby="plaza-title">
    <div class="plaza__inner app-enter">
      <header class="plaza__head">
        <h1 id="plaza-title" class="plaza__title">{{ t('bankHome.plaza.title') }}<span v-if="!loading" class="plaza__count" :aria-label="t('bankHome.spaces.total', { count: levels.length ? visible.length : total })">{{ levels.length ? visible.length : total }}</span></h1>
        <div class="plaza__actions">
          <ListSearch v-model="q" class="plaza__search" :placeholder="t('bankHome.plaza.searchPlaceholder')" @update:model-value="onSearch" />
          <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ category: '', sort: 'popular' }" />
          <t-button class="plaza__apply" theme="primary" :title="t('bankHome.plaza.apply')" :aria-label="t('bankHome.plaza.apply')" @click="openPicker">
            <template #icon><t-icon name="upload" /></template><span class="plaza__apply-label">{{ t('bankShare.plazaPage.apply') }}</span>
          </t-button>
        </div>
      </header>

      <ul v-if="loading" class="grid" aria-hidden="true">
        <li v-for="n in 8" :key="n" class="card card--skeleton">
          <span class="app-skeleton sk-icon" /><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--long" /><span class="app-skeleton sk-line sk-line--short" />
        </li>
      </ul>
      <div v-else-if="failed" class="empty" role="alert">
        <span class="empty__icon" aria-hidden="true"><t-icon name="error-circle" size="22px" /></span>
        <h2>{{ t('bankHome.state.loadFailed') }}</h2>
        <t-button variant="outline" @click="load">{{ t('bankHome.state.retry') }}</t-button>
      </div>
      <div v-else-if="!visible.length" class="empty">
        <span class="empty__icon" aria-hidden="true"><t-icon :name="q.trim() ? 'search' : (category ? CATEGORY_ICON[category] || 'layers' : levels.length ? 'filter' : 'internet')" size="22px" /></span>
        <h2>{{ q.trim() ? t('bankShare.list.emptySearch') : category ? t('bankShare.plazaPage.emptyCategory', { name: category }) : levels.length ? t('bankShare.filter.empty') : t('bankShare.plazaPage.empty') }}</h2>
        <div class="empty__actions">
          <t-button v-if="filtered || levels.length" variant="outline" @click="showAll">{{ t('bankHome.plaza.showAll') }}</t-button>
          <t-button v-else variant="outline" @click="openPicker">{{ t('bankHome.plaza.apply') }}</t-button>
        </div>
      </div>
      <ul v-else class="grid" :class="{ 'app-stagger': firstPaint }">
        <li v-for="(kb, i) in visible" :key="kb.kb_id" class="card app-lift" :style="{ '--i': i }">
          <RouterLink class="card__main" :to="{ name: 'knowledgeBaseDetail', params: { kbId: kb.kb_id } }">
            <span class="card__top">
              <WaterTown class="card__icon" :variant="i % 3 === 0 ? 'bridge' : i % 3 === 1 ? 'canal' : 'rice'" />
              <strong class="card__title" :title="kb.name">{{ kb.name }}</strong>
              <t-icon name="arrow-right" size="14px" />
            </span>
            <span class="card__meta">{{ meta(kb) }} · {{ formatUpdated(kb.updated_at, t) }}更新</span>
          </RouterLink>
          <div v-if="previews[kb.kb_id]?.length" class="preview">
            <RouterLink v-for="file in previews[kb.kb_id]" :key="file.id" :to="{name:'knowledgeBaseDetail',params:{kbId:kb.kb_id},query:{knowledge_id:file.id}}">
              <span>{{ file.title || file.file_name }}</span><time>{{ formatUpdated(file.updated_at, t) }}</time>
            </RouterLink>
          </div>
          <div v-else class="card__desc">{{ kb.my_level === 'search_only' ? t('bankShare.plazaPage.searchOnly') : previews[kb.kb_id] === null ? '预览暂不可用，打开知识库查看' : kb.description || '打开知识库查看详情' }}</div>
          <div class="card__foot">
            <AccessLevelTag :level="kb.my_level" hint />
            <ClassificationBadge :source="kb" />
            <span class="card__cat">{{ kb.category || '其他' }}</span>
          </div>
        </li>
      </ul>

      <t-pagination v-if="!loading && !failed && total > PAGE_SIZE" class="plaza__pager" :total="total" :current="page"
        :page-size="PAGE_SIZE" :show-page-size="false" size="small" @current-change="onPage" />
    </div>

    <t-dialog attach="body" placement="center" v-model:visible="picker" :header="t('bankHome.plaza.pickerTitle')" width="min(520px, 94vw)"
      :confirm-btn="{ content: t('bankHome.plaza.pickerNext'), disabled: !chosen }" :cancel-btn="{ content: t('bankHome.plaza.pickerCancel') }"
      @confirm="next">
      <p class="picker__desc">{{ t('bankShare.dialog.modes.plaza.caption') }}</p>
      <t-skeleton v-if="pickerLoading" :row-col="[1, 1, 1]" animation="flashed" />
      <div v-else-if="pickerFailed" class="picker__state" role="alert">
        <span>{{ t('bankHome.state.loadFailed') }}</span>
        <t-button variant="text" size="small" @click="openPicker">{{ t('bankHome.state.retry') }}</t-button>
      </div>
      <p v-else-if="!mine.some(eligible)" class="picker__state">{{ t('bankShare.plazaPage.pickerEmpty') }}</p>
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
.plaza{box-sizing:border-box;flex:1;min-height:0;min-width:0;overflow:auto;padding:var(--app-space-8) var(--app-page-pad) var(--app-space-10);background:var(--app-bg);color:var(--app-ink)}
.plaza__inner{max-width:1200px;margin:0 auto}
.plaza__head{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-3) var(--app-space-4);flex-wrap:wrap;margin-bottom:var(--app-space-5)}
.plaza__title{display:flex;align-items:baseline;gap:var(--app-space-2);min-width:0;margin:0;font-size:var(--app-page-title);font-weight:600;line-height:1.3;letter-spacing:-.01em}
.plaza__count{color:var(--app-ink-3);font-size:var(--app-text-lg);font-weight:400;font-variant-numeric:tabular-nums;letter-spacing:0}
.plaza__actions{display:flex;align-items:center;gap:var(--app-space-2);min-width:0}
.plaza__apply{margin-left:var(--app-space-2)}
.empty{display:grid;justify-items:center;gap:var(--app-space-2);padding:var(--app-space-10) var(--app-space-4);text-align:center;background:var(--app-surface);border:1px dashed var(--app-line-strong);border-radius:var(--app-radius-xl)}
.empty__icon{display:grid;place-items:center;width:48px;height:48px;margin-bottom:var(--app-space-2);border-radius:var(--app-radius-xl);background:var(--app-sidebar);border:1px solid var(--app-line);color:var(--app-ink-2)}
.empty h2{margin:0;font-size:var(--app-text-lg);font-weight:600}
.empty p{margin:0 0 var(--app-space-2);max-width:420px;color:var(--app-ink-2);font-size:var(--app-text-md);line-height:1.6}
.empty__actions{display:flex;gap:var(--app-space-2);flex-wrap:wrap;justify-content:center}
.plaza__head{background:color-mix(in srgb,var(--app-space-plaza) 24%,transparent);padding:var(--app-space-2) var(--app-space-3);border-radius:var(--app-radius-lg)}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(310px,1fr));gap:var(--app-space-3);margin:0;padding:0;list-style:none;align-items:start}
.card{display:flex;flex-direction:column;min-width:0;background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);box-shadow:var(--app-elev-1)}
.card--skeleton{display:grid;gap:var(--app-space-2);align-content:start;min-height:144px;padding:var(--app-space-3);box-sizing:border-box}
.sk-icon{display:block;width:44px;height:44px;border-radius:var(--app-radius-lg);margin-bottom:var(--app-space-2)}
.sk-line{display:block;width:50%;height:12px}
.sk-line--long{width:90%}
.sk-line--short{width:40%;height:10px}
.card__main{display:grid;gap:var(--app-space-1);padding:var(--app-space-3) var(--app-space-4) var(--app-space-1);color:inherit;text-decoration:none}
.card__top{display:flex;align-items:center;gap:var(--app-space-2);min-width:0}
.card__top :deep(.t-icon){margin-left:auto;flex:none}
.card__icon{width:54px;flex:none;color:var(--app-ink-2)}
.card__title{font-size:var(--app-text-base);font-weight:600;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.card__desc,.preview{padding:0 var(--app-space-4) var(--app-space-3);font-size:var(--app-text-sm);color:var(--app-ink-2)}
.preview a{display:flex;gap:var(--app-space-2);color:inherit;text-decoration:none;line-height:1.8}
.preview a:hover{color:var(--app-ink);text-decoration:underline}
.preview time{margin-left:auto;white-space:nowrap}
.preview span,.card__desc{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.card__meta{color:var(--app-ink-3);font-size:var(--app-text-sm);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-variant-numeric:tabular-nums}
.card__foot{display:flex;align-items:center;gap:var(--app-space-2);min-height:38px;padding:0 var(--app-space-4);box-sizing:border-box;border-top:1px solid var(--app-line)}
.card__cat{margin-left:auto;color:var(--app-ink-3);font-size:var(--app-text-sm);white-space:nowrap}
.card__quiet{min-width:0;color:var(--app-ink-3);font-size:var(--app-text-sm);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.plaza__pager{margin-top:var(--app-space-4)}
.picker__desc{margin:0 0 var(--app-space-3);color:var(--app-ink-2);font-size:var(--app-text-md);line-height:1.6}
.picker__state{margin:var(--app-space-2) 0;color:var(--app-ink-3)}
.picker__list{display:grid;gap:2px;max-height:320px;overflow:auto;width:100%}
.picker__item{display:flex;align-items:center;min-height:40px;padding:0 var(--app-space-2);border-radius:var(--app-radius-sm)}
.picker__item:hover{background:var(--app-hover)}
.picker__name{font-weight:500;margin-right:var(--app-space-2)}
.picker__item small{color:var(--app-ink-3);font-size:var(--app-text-sm)}
.plaza :is(a,button):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
@media (max-width:720px){
  .plaza{padding:var(--app-space-5) var(--app-space-4) var(--app-space-8)}
  .plaza__actions{flex:1 1 100%;--app-control-h:44px}
  .plaza__search{flex:1 1 0;width:auto;min-width:0}
  .plaza__apply{margin-left:0;width:var(--app-control-h);height:var(--app-control-h);padding:0}
  .plaza__apply-label{display:none}
  .grid{grid-template-columns:minmax(0,1fr)}
}
</style>
