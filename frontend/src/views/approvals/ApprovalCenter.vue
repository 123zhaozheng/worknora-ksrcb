<script setup lang="ts">
// Approval center (contract §3.7): an inbox — list on the left, one request on the right.
// Route: /platform/approvals/:kind?/:id?  (+ ?box=todo|mine|done)
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { bankSpace, useBankMe, type ApprovalBox, type ApprovalItem, type ApprovalKind, type ApprovalList, type RequestStatus } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ListSearch from '@/components/bank/ListSearch.vue'
import FilterPopover, { type FilterGroup, type FilterModel } from '@/components/bank/FilterPopover.vue'
import ApprovalDetail from './ApprovalDetail.vue'
import PersonAvatar from './PersonAvatar.vue'
import StatusPill from './StatusPill.vue'
import { relativeTime } from './format'

const KINDS: readonly ApprovalKind[] = ['registration', 'department_share', 'plaza_publish']
const DESKTOP = '(min-width: 961px)'
const { t } = useI18n()
const route = useRoute(), router = useRouter(), auth = useAuthStore()
const bankMe = useBankMe()
const me = bankMe.me

const isSystemAdmin = computed(() => me.value ? me.value.is_system_admin : !!auth.isSystemAdmin)
const adminOf = computed(() => me.value?.administered_departments ?? [])
const isApprover = computed(() => isSystemAdmin.value || adminOf.value.length > 0)
const roleText = computed(() => isSystemAdmin.value ? t('bankAdmin.approvals.roleSystem')
  : adminOf.value.length ? t('bankAdmin.approvals.roleDepartment', { departments: adminOf.value.map(d => d.name).join('、') })
  : '')
const boxes = computed<ApprovalBox[]>(() => isApprover.value ? ['todo', 'mine', 'done'] : ['mine'])
const boxLabel = (b: ApprovalBox) => t(`bankAdmin.approvals.box${b[0].toUpperCase()}${b.slice(1)}`)

const routeKind = computed(() => KINDS.includes(route.params.kind as ApprovalKind) ? route.params.kind as ApprovalKind : undefined)
const routeId = computed(() => routeKind.value && typeof route.params.id === 'string' && route.params.id ? route.params.id : undefined)
const box = computed<ApprovalBox>(() => {
  const q = route.query.box as ApprovalBox
  return boxes.value.includes(q) ? q : boxes.value[0]
})
const kind = ref<ApprovalKind | ''>('')
// Status narrows the loaded box in the browser (the list API filters by kind only).
const status = ref<RequestStatus | ''>('')
const STATUSES: RequestStatus[] = ['pending', 'approved', 'rejected', 'withdrawn']
const query = ref(''), debounced = ref('')
const list = ref<ApprovalList | null>(null)
const loading = ref(false), failed = ref(false)
const detailRef = ref<InstanceType<typeof ApprovalDetail> | null>(null)
const desktop = ref(true)
// The row just decided: flashes once with its new status, then leaves the list.
const decided = ref<{ key: string; status?: RequestStatus } | null>(null)

// Which kinds make sense in each box: nobody "initiates" a registration while signed in,
// and only system administrators handle plaza publication.
const chipKinds = computed<ApprovalKind[]>(() => box.value === 'mine'
  ? ['department_share', 'plaza_publish']
  : KINDS.filter(k => k !== 'plaza_publish' || isSystemAdmin.value))
const counts = computed(() => list.value?.counts)
// `counts` are always the pending (todo) numbers, so they only label the chips in the todo box.
const showCounts = computed(() => box.value === 'todo')
const allCount = computed(() => chipKinds.value.reduce((n, k) => n + (counts.value?.[k] ?? 0), 0))
const todoCount = computed(() => counts.value?.todo ?? me.value?.pending_approvals ?? 0)
const allItems = computed(() => list.value?.items ?? [])
const items = computed(() => status.value ? allItems.value.filter(i => i.status === status.value) : allItems.value)
const filterGroups = computed<FilterGroup[]>(() => {
  const groups: FilterGroup[] = [{ key: 'kind', label: t('bankShare.filter.kind'), type: 'single', options: [
    { value: '', label: t('bankAdmin.approvals.all'), count: showCounts.value && allCount.value ? allCount.value : undefined },
    ...chipKinds.value.map(k => ({ value: k, label: t(`bankSpace.kind.${k}`), count: showCounts.value ? counts.value?.[k] ?? 0 : undefined })),
  ] }]
  if (box.value !== 'todo') groups.push({ key: 'status', label: t('bankShare.filter.status'), type: 'single',
    options: STATUSES.map(s => ({ value: s, label: t(`bankSpace.status.${s}`), count: allItems.value.filter(i => i.status === s).length })) })
  return groups
})
const filterModel = computed<FilterModel>({
  get: () => ({ kind: kind.value, status: status.value }),
  set: v => { kind.value = (v.kind || '') as ApprovalKind | ''; status.value = (v.status || '') as RequestStatus | '' },
})
const selectedKey = computed(() => routeKind.value && routeId.value ? `${routeKind.value}:${routeId.value}` : '')
const keyOf = (item: ApprovalItem) => `${item.kind}:${item.id}`
const selectionPending = computed(() => loading.value || query.value.trim() !== debounced.value)

let call: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined, flashTimer: ReturnType<typeof setTimeout> | undefined
let mq: MediaQueryList | undefined
async function loadList(syncSelection = false) {
  call?.abort(); const c = call = new AbortController()
  loading.value = true; failed.value = false
  try {
    const next = await bankSpace.approvals({ box: box.value, kind: kind.value || undefined, q: debounced.value || undefined }, c.signal)
    if (c.signal.aborted) return
    list.value = next
    autoSelect(syncSelection)
  } catch {
    if (!c.signal.aborted) {
      failed.value = true; list.value = null
      if (syncSelection && routeId.value) go({ item: null })
    }
  } finally { if (!c.signal.aborted) loading.value = false }
}
// Preserve direct links on entry. When the user filters the list, keep the
// selected request only if it is still part of the results.
function autoSelect(syncSelection = false) {
  if (routeId.value && (!syncSelection || items.value.some(i => keyOf(i) === selectedKey.value))) return
  const first = desktop.value ? items.value[0] : null
  if (first || routeId.value) go({ item: first ?? null })
}
function onMedia() { desktop.value = !!mq?.matches; autoSelect() }
watch(query, v => { clearTimeout(timer); timer = setTimeout(() => { debounced.value = v.trim() }, 300) })
watch(box, () => { status.value = ''; if (kind.value && !chipKinds.value.includes(kind.value)) kind.value = '' })
watch([box, kind, debounced], () => { void loadList(true) })
watch(status, () => { if (!loading.value) autoSelect(true) })
onMounted(async () => {
  if (typeof window !== 'undefined' && window.matchMedia) {
    mq = window.matchMedia(DESKTOP); desktop.value = mq.matches; mq.addEventListener?.('change', onMedia)
  }
  await bankMe.ensure(); void loadList()
})
onBeforeUnmount(() => { call?.abort(); clearTimeout(timer); clearTimeout(flashTimer); mq?.removeEventListener?.('change', onMedia) })

function go(next: { box?: ApprovalBox; item?: ApprovalItem | null }) {
  const b = next.box ?? box.value
  const params: Record<string, string> = {}
  const item = next.item === undefined ? (routeKind.value && routeId.value ? { kind: routeKind.value, id: routeId.value } : null) : next.item
  if (item) { params.kind = item.kind; params.id = item.id }
  const target = { name: 'approvals', params, query: b === boxes.value[0] ? {} : { box: b } }
  try { void router.replace(target).catch(() => undefined) } catch { /* route not registered yet */ }
}
function selectBox(b: string | number) { go({ box: b as ApprovalBox, item: null }) }
function select(item: ApprovalItem) { go({ item }) }
function onChanged(status?: RequestStatus) {
  void bankMe.refresh()
  clearTimeout(flashTimer)
  if (!selectedKey.value) { void loadList(); return }
  decided.value = { key: selectedKey.value, status }
  flashTimer = setTimeout(() => { decided.value = null; void loadList(true) }, 900)
}
function itemMeta(item: ApprovalItem) {
  const { name, department_name } = item.applicant
  const namedInTitle = item.kind === 'registration' && item.title.endsWith('：' + name)
  return [namedInTitle ? '' : name, department_name].filter(Boolean).join(' · ')
}
const isEmpty = computed(() => !!list.value && !loading.value && !failed.value && !items.value.length && !selectedKey.value)
const filtering = computed(() => !!(debounced.value || kind.value || status.value))
function clearFilters() { query.value = ''; kind.value = ''; status.value = '' }
const emptyText = computed(() => filtering.value ? t('bankAdmin.approvals.emptyFiltered')
  : t(`bankAdmin.approvals.empty${box.value[0].toUpperCase()}${box.value.slice(1)}`))
</script>

<template>
  <div class="approval-center" :class="{ 'has-selection': !!selectedKey }">
    <header class="approval-center__head">
      <h1>{{ t('bankAdmin.approvals.title') }}</h1>
      <span v-if="roleText" class="role-tag" :title="roleText">{{ roleText }}</span>
      <div class="approval-center__tools">
        <ListSearch v-model="query" class="search" :placeholder="t('bankAdmin.approvals.searchPlaceholder')" />
        <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ kind: '', status: '' }" />
      </div>
    </header>

    <div class="approval-center__bar">
      <t-tabs :value="box" class="approval-center__tabs" @change="selectBox">
        <t-tab-panel v-for="b in boxes" :key="b" :value="b">
          <template #label>
            <span class="tab-label">{{ boxLabel(b) }}<span v-if="b === 'todo' && todoCount" :key="todoCount" class="tab-count">{{ todoCount }}</span></span>
          </template>
        </t-tab-panel>
      </t-tabs>
    </div>

    <div class="approval-center__body" :class="{ 'is-empty': isEmpty }">
      <section class="approval-list" :aria-busy="loading" :aria-label="boxLabel(box)">
        <div v-if="loading && !list" class="approval-list__skeleton" role="status" :aria-label="t('bankAdmin.common.loading')">
          <div v-for="n in 5" :key="n" class="skeleton-row"><span class="app-skeleton skeleton-row__avatar" /><span class="skeleton-row__lines"><span class="app-skeleton" style="width:72%" /><span class="app-skeleton" style="width:46%" /></span></div>
        </div>
        <div v-else-if="failed" class="approval-list__state" role="alert">
          <span class="empty-glyph" aria-hidden="true"><KxzIcon name="error-circle" size="20px" /></span>
          <p>{{ t('bankAdmin.common.loadFailed') }}</p>
          <t-button variant="outline" @click="loadList(true)"><template #icon><KxzIcon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
        </div>
        <div v-else-if="!items.length" class="approval-list__state">
          <span class="empty-glyph" aria-hidden="true"><KxzIcon name="task-checked" size="20px" /></span>
          <p class="approval-list__title">{{ emptyText }}</p>
          <t-button v-if="filtering" variant="outline" @click="clearFilters">{{ t('bankAdmin.approvals.clearFilters') }}</t-button>
          <t-button v-else-if="box !== 'todo' && boxes.includes('todo') && todoCount" variant="outline" @click="selectBox('todo')">{{ t('bankAdmin.approvals.goTodo', { n: todoCount }) }}</t-button>
        </div>
        <ul v-else :inert="selectionPending">
          <li v-for="item in items" :key="keyOf(item)">
            <button type="button" class="approval-row" :aria-current="selectedKey === keyOf(item) ? 'true' : undefined" @click="select(item)">
              <PersonAvatar :name="item.applicant.name" :size="32" />
              <span class="approval-row__body">
                <span class="approval-row__line">
                  <span class="approval-row__title">{{ item.title }}</span>
                  <time class="approval-row__time" :datetime="item.created_at">{{ relativeTime(item.created_at, t) }}</time>
                </span>
                <span class="approval-row__line approval-row__line--meta">
                  <span class="approval-row__meta">{{ itemMeta(item) }}</span>
                  <StatusPill v-if="box !== 'todo' || item.status !== 'pending' || item.escalated || decided?.key === keyOf(item)"
                    :status="decided?.key === keyOf(item) && decided.status ? decided.status : item.status"
                    :label="item.escalated && item.status === 'pending' && decided?.key !== keyOf(item) ? t('bankAdmin.approvals.escalated') : undefined" />
                  <AccessLevelTag v-if="item.level" :level="item.level" />
                </span>
              </span>
            </button>
          </li>
        </ul>
      </section>

      <div class="approval-pane" :inert="selectionPending" :aria-busy="selectionPending">
        <ApprovalDetail v-if="routeKind && routeId" ref="detailRef" :key="selectedKey" :kind="routeKind" :id="routeId"
          :can-decide="box === 'todo' && isApprover" :me-id="me?.user_id" @changed="onChanged" @back="go({ item: null })" />
        <div v-else class="approval-pane__empty">
          <span class="empty-glyph" aria-hidden="true"><KxzIcon name="file-search" size="20px" /></span>
          <p>{{ items.length ? t('bankAdmin.approvals.pickShort') : emptyText }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.approval-center{box-sizing:border-box;flex:1;min-width:0;min-height:0;display:flex;flex-direction:column;width:100%;max-width:calc(1200px + 2 * var(--app-page-pad));margin:0 auto;padding:24px var(--app-page-pad);color:var(--app-ink);overflow:auto}
.approval-center__head{display:flex;align-items:center;gap:12px;min-width:0}
.approval-center__head h1{margin:0;font-size:var(--app-page-title);font-weight:600;line-height:28px;white-space:nowrap}
.role-tag{min-width:0;flex:0 1 auto;padding:0 8px;border-radius:var(--app-radius-xs);background:var(--app-sidebar);color:var(--app-ink-2);font-size:var(--app-text-xs);line-height:22px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.approval-center__tools{margin-left:auto;display:flex;align-items:center;gap:8px;min-width:0}
.approval-center__tools .search{width:208px}
.approval-center__bar{margin:12px 0 16px;border-bottom:1px solid var(--app-line)}
.approval-center__tabs{min-width:0;background:transparent}
.approval-center__tabs :deep(.t-tabs__content),
.approval-center__tabs :deep(.t-tabs__nav-container.t-is-top::after){display:none}
.approval-center__tabs :deep(.t-tabs__nav-item){height:40px;padding:0 16px}
.approval-center__tabs :deep(.t-tabs__nav-item-text-wrapper){color:var(--app-ink-2);font-size:var(--app-text-base);font-weight:500}
.approval-center__tabs :deep(.t-tabs__nav-item.t-is-active .t-tabs__nav-item-text-wrapper){color:var(--app-ink);font-weight:600}
.approval-center__tabs :deep(.t-tabs__bar){height:2px;background:var(--app-ink);transition:none}
.tab-label{display:inline-flex;align-items:center;gap:4px}
.tab-count{display:inline-grid;place-items:center;min-width:18px;height:18px;line-height:18px;padding:0 4px;border-radius:var(--app-radius-pill);background:var(--app-badge);color:var(--app-on-badge,white);font-size:var(--app-text-xs);font-weight:600;font-variant-numeric:tabular-nums}
.approval-center__body{flex:1;display:grid;grid-template-columns:minmax(304px,38%) minmax(0,1fr);gap:16px;min-height:0}
.approval-list,.approval-pane{min-width:0;min-height:0;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-surface)}
.approval-list{align-self:start;min-height:min(100%,200px);max-height:100%;overflow:auto;scrollbar-gutter:stable}
.approval-list ul{list-style:none;margin:0;padding:4px 0 4px 4px}
.approval-list li+li{border-top:1px solid var(--app-line)}
.approval-row{position:relative;display:flex;align-items:center;gap:12px;width:100%;min-height:64px;box-sizing:border-box;padding:8px 12px;border:0;border-radius:var(--app-radius-sm);background:transparent;text-align:left;font:inherit;color:inherit;cursor:pointer;transition:background-color var(--app-motion-fast) ease-out}
.approval-row:hover{background:var(--app-hover)}
.approval-row[aria-current]{background:var(--app-sidebar)}
.approval-row[aria-current]::before{content:'';position:absolute;inset:4px auto 4px 0;width:3px;border-radius:calc(var(--app-radius-xs) / 2);background:var(--app-ink)}
.approval-row[aria-current] .approval-row__title{font-weight:600}
.approval-row:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px;transition:none}
.approval-row__body{flex:1;min-width:0;display:grid;gap:4px}
.approval-row__line{display:flex;align-items:center;gap:8px;min-width:0}
.approval-row__title{flex:1;min-width:0;font-size:var(--app-text-base);font-weight:500;line-height:22px;overflow-wrap:anywhere}
.approval-row__time{flex:none;color:var(--app-ink-2);font-size:var(--app-text-xs);font-variant-numeric:tabular-nums}
.approval-row__line--meta{flex-wrap:wrap;gap:4px;color:var(--app-ink-2);font-size:var(--app-text-sm);line-height:20px}
.approval-row__meta{flex:1 1 116px;min-width:0;overflow-wrap:anywhere}
.approval-list__skeleton{padding:8px 16px}
.skeleton-row{display:flex;gap:12px;align-items:flex-start;height:64px;box-sizing:border-box;padding:12px 0}
.skeleton-row__avatar{flex:none;width:28px;height:28px;border-radius:var(--app-radius-pill)}
.skeleton-row__lines{flex:1;display:grid;gap:8px}
.skeleton-row__lines span{display:block;height:12px}
.approval-list__state,.approval-pane__empty{display:grid;justify-items:center;align-content:center;gap:12px;padding:32px 16px;color:var(--app-ink-2);text-align:center}
.approval-list__state p,.approval-pane__empty p{margin:0}
.approval-list__title{color:var(--app-ink);font-weight:600}
.approval-center__body.is-empty{grid-template-columns:minmax(0,1fr)}
.approval-center__body.is-empty .approval-pane{display:none}
.approval-pane{overflow:hidden}
.approval-pane__empty{height:100%;box-sizing:border-box}
.empty-glyph{display:grid;place-items:center;width:40px;height:40px;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}
@media (prefers-reduced-motion:reduce){.approval-row{transition:none}}
@media (max-width:960px){
  .approval-center__body{flex:none;grid-template-columns:minmax(0,1fr);gap:0}
  .approval-list{min-height:0;max-height:none;overflow:visible}
  .approval-pane{overflow:visible}
  .approval-center:not(.has-selection) .approval-pane{display:none}
  .approval-center.has-selection .approval-list,.approval-center.has-selection .approval-center__bar,.approval-center.has-selection .approval-center__tools{display:none}
  .approval-center.has-selection .approval-center__body{margin-top:16px}
}
@media (max-width:560px){
  .approval-center{padding:16px}
  .approval-center__head{flex-wrap:wrap}
  .approval-center__tools{margin-left:0;width:100%}
  .approval-center__tools .search{flex:1 1 0;width:auto;min-width:0}
  .approval-center__tabs :deep(.t-tabs__nav-item){padding-inline:12px}
  .approval-row{min-height:64px}
}
</style>
