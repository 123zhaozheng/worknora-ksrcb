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
import { KIND_ICON, relativeTime } from './format'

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
const loading = ref(false), failed = ref(false), entering = ref(true)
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
    if (entering.value) setTimeout(() => { entering.value = false }, 600)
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
  return [item.applicant.name, item.applicant.department_name].filter(Boolean).join(' · ')
}
const isEmpty = computed(() => !!list.value && !loading.value && !failed.value && !items.value.length && !selectedKey.value)
const filtering = computed(() => !!(debounced.value || kind.value || status.value))
function clearFilters() { query.value = ''; kind.value = ''; status.value = '' }
const emptyText = computed(() => filtering.value ? t('bankAdmin.approvals.emptyFiltered')
  : t(`bankAdmin.approvals.empty${box.value[0].toUpperCase()}${box.value.slice(1)}`))
</script>

<template>
  <div class="approval-center app-enter" :class="{ 'has-selection': !!selectedKey }">
    <header class="approval-center__head">
      <h1>{{ t('bankAdmin.approvals.title') }}</h1>
      <span v-if="roleText" class="role-tag">{{ roleText }}</span>
    </header>

    <div class="approval-center__bar">
      <t-tabs :value="box" class="approval-center__tabs" @change="selectBox">
        <t-tab-panel v-for="b in boxes" :key="b" :value="b">
          <template #label>
            <span class="tab-label">{{ boxLabel(b) }}<span v-if="b === 'todo' && todoCount" :key="todoCount" class="tab-count app-count-bump">{{ todoCount }}</span></span>
          </template>
        </t-tab-panel>
      </t-tabs>
      <div class="approval-center__tools">
        <ListSearch v-model="query" class="search" :placeholder="t('bankAdmin.approvals.searchPlaceholder')" />
        <FilterPopover v-model="filterModel" :groups="filterGroups" :defaults="{ kind: '', status: '' }" />
      </div>
    </div>

    <div class="approval-center__body" :class="{ 'is-empty': isEmpty }">
      <section class="approval-list" :aria-busy="loading" :aria-label="boxLabel(box)">
        <div v-if="loading && !list" class="approval-list__skeleton" role="status" :aria-label="t('bankAdmin.common.loading')">
          <div v-for="n in 5" :key="n" class="skeleton-row"><span class="app-skeleton skeleton-row__avatar" /><span class="skeleton-row__lines"><span class="app-skeleton" style="width:72%" /><span class="app-skeleton" style="width:46%" /></span></div>
        </div>
        <div v-else-if="failed" class="approval-list__state" role="alert">
          <span class="empty-glyph" aria-hidden="true"><t-icon name="error-circle" size="20px" /></span>
          <p>{{ t('bankAdmin.common.loadFailed') }}</p>
          <t-button variant="outline" @click="loadList(true)"><template #icon><t-icon name="refresh" /></template>{{ t('bankAdmin.common.retry') }}</t-button>
        </div>
        <div v-else-if="!items.length" class="approval-list__state">
          <span class="empty-glyph" aria-hidden="true"><t-icon name="task-checked" size="20px" /></span>
          <p class="approval-list__title">{{ emptyText }}</p>
          <t-button v-if="filtering" variant="outline" @click="clearFilters">{{ t('bankAdmin.approvals.clearFilters') }}</t-button>
          <t-button v-else-if="box !== 'todo' && boxes.includes('todo') && todoCount" variant="outline" @click="selectBox('todo')">{{ t('bankAdmin.approvals.goTodo', { n: todoCount }) }}</t-button>
        </div>
        <TransitionGroup v-else tag="ul" name="approval-row" :class="{ 'app-stagger': entering }" :inert="selectionPending">
          <li v-for="(item, i) in items" :key="keyOf(item)" :style="{ '--i': i }">
            <button type="button" class="approval-row" :class="{ 'is-decided app-flash': decided?.key === keyOf(item) }"
              :aria-current="selectedKey === keyOf(item) ? 'true' : undefined" @click="select(item)">
              <span class="approval-row__mark" :class="{ 'is-unread': box === 'todo' && item.status === 'pending', 'is-escalated': item.escalated && item.status === 'pending' }" aria-hidden="true" />
              <PersonAvatar :name="item.applicant.name" :size="28" />
              <span class="approval-row__body">
                <span class="approval-row__line">
                  <span class="approval-row__title">{{ item.title }}</span>
                  <StatusPill v-if="decided?.key === keyOf(item) && decided.status" :status="decided.status" />
                  <time v-else class="approval-row__time" :datetime="item.created_at">{{ relativeTime(item.created_at, t) }}</time>
                </span>
                <span class="approval-row__line approval-row__line--meta">
                  <span class="approval-row__kind"><t-icon :name="KIND_ICON[item.kind]" size="12px" aria-hidden="true" />{{ t(`bankSpace.kind.${item.kind}`) }}</span>
                  <span class="approval-row__meta">{{ itemMeta(item) }}</span>
                  <span v-if="item.escalated && item.status === 'pending'" class="approval-row__esc">{{ t('bankAdmin.approvals.escalated') }}</span>
                  <StatusPill v-else-if="box !== 'todo'" :status="item.status" class="approval-row__status" />
                  <AccessLevelTag v-else-if="item.level" :level="item.level" class="approval-row__status" />
                </span>
              </span>
            </button>
          </li>
        </TransitionGroup>
      </section>

      <div class="approval-pane" :inert="selectionPending" :aria-busy="selectionPending">
        <Transition name="approval-pane" mode="out-in">
          <ApprovalDetail v-if="routeKind && routeId" ref="detailRef" :key="selectedKey" :kind="routeKind" :id="routeId"
            :can-decide="box === 'todo' && isApprover" :me-id="me?.user_id" @changed="onChanged" @back="go({ item: null })" />
          <div v-else class="approval-pane__empty">
            <span class="empty-glyph" aria-hidden="true"><t-icon name="file-search" size="20px" /></span>
            <p>{{ items.length ? t('bankAdmin.approvals.pickShort') : emptyText }}</p>
          </div>
        </Transition>
      </div>
    </div>
  </div>
</template>

<style scoped>
.approval-center{box-sizing:border-box;flex:1;min-height:0;display:flex;flex-direction:column;width:100%;max-width:calc(1200px + 2 * var(--app-page-pad));margin:0 auto;padding:var(--app-space-8) var(--app-page-pad) var(--app-space-6);color:var(--app-ink);overflow:auto}
.approval-center__head{display:flex;align-items:center;gap:var(--app-space-3);min-width:0}
.approval-center__head h1{margin:0;font-size:var(--app-page-title);font-weight:600;line-height:1.3;letter-spacing:-.005em}
.role-tag{display:inline-flex;align-items:center;height:22px;padding:0 var(--app-space-2);border:1px solid var(--app-line);border-radius:var(--app-radius-pill);color:var(--app-ink-2);font-size:var(--app-text-sm);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:60%}
.approval-center__bar{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-3);margin:var(--app-space-4) 0 var(--app-space-4);border-bottom:1px solid var(--app-line)}
.approval-center__tabs{flex:1 1 auto;min-width:0;background:transparent}
.approval-center__tabs :deep(.t-tabs__content){display:none}
.approval-center__tabs :deep(.t-tabs__nav-container.t-is-top::after){display:none}
.approval-center__tabs :deep(.t-tabs__nav-item){height:40px;padding:0 var(--app-space-3)}
.approval-center__tabs :deep(.t-tabs__nav-item:first-child){padding-left:0}
.approval-center__tabs :deep(.t-tabs__nav-item-text-wrapper){color:var(--app-ink-3);font-size:var(--app-text-md);font-weight:500}
.approval-center__tabs :deep(.t-tabs__nav-item.t-is-active .t-tabs__nav-item-text-wrapper){color:var(--app-ink)}
.approval-center__tabs :deep(.t-tabs__bar){height:2px;background:var(--app-ink)}
.tab-label{display:inline-flex;align-items:center;gap:6px}
.tab-count{display:inline-grid;place-items:center;min-width:18px;height:18px;line-height:18px;padding:0 5px;box-sizing:border-box;border-radius:var(--app-radius-pill);background:var(--app-badge);color:var(--app-surface);font-size:var(--app-text-xs);font-weight:600;font-variant-numeric:tabular-nums}
.approval-center__tools{flex:none;display:flex;align-items:center;gap:var(--app-space-2);padding-bottom:var(--app-space-2)}
.approval-center__body{flex:1;display:grid;grid-template-columns:minmax(320px,400px) minmax(0,1fr);min-height:520px;border:1px solid var(--app-line);border-radius:var(--app-radius-xl);background:var(--app-surface);box-shadow:var(--app-elev-1);overflow:hidden}
.approval-list{position:relative;border-right:1px solid var(--app-line);overflow:auto;min-width:0;min-height:0}
.approval-list ul{position:relative;list-style:none;margin:0;padding:var(--app-space-1) 0}
.approval-list li{position:relative;padding:0 var(--app-space-1)}
.approval-row{position:relative;display:flex;align-items:flex-start;gap:var(--app-space-3);width:100%;min-height:64px;box-sizing:border-box;padding:var(--app-space-3) var(--app-space-3) var(--app-space-3) var(--app-space-4);border:0;border-radius:var(--app-radius-md);background:transparent;text-align:left;font:inherit;color:inherit;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.approval-row:hover{background:var(--app-hover)}
.approval-row[aria-current]{background:var(--app-selected)}
.approval-row.is-decided{background:transparent}
.approval-row:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:-2px}
.approval-row__mark{position:absolute;left:6px;top:24px;width:6px;height:6px;border-radius:var(--app-radius-pill);background:transparent}
.approval-row__mark.is-unread{background:var(--app-ink)}
.approval-row__mark.is-escalated{background:var(--app-status-pending)}
.approval-row .person-avatar{margin-top:1px}
.approval-row__body{flex:1;min-width:0;display:grid;gap:3px}
.approval-row__line{display:flex;align-items:center;gap:var(--app-space-2);min-width:0}
.approval-row__title{flex:1;min-width:0;font-weight:500;line-height:21px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.approval-row__time{flex:none;color:var(--app-ink-3);font-size:var(--app-text-sm);font-variant-numeric:tabular-nums}
.approval-row__line--meta{color:var(--app-ink-3);font-size:var(--app-text-sm);line-height:20px}
.approval-row__kind{flex:none;display:inline-flex;align-items:center;gap:4px;color:var(--app-ink-2)}
.approval-row__meta{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.approval-row__meta::before{content:'·';margin-right:var(--app-space-2);color:var(--app-line-strong)}
.approval-row__esc{flex:none;color:var(--app-status-pending);font-weight:500}
.approval-row__status{flex:none}
.approval-row-enter-active,.approval-row-leave-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-out)}
.approval-row-enter-from{opacity:0;transform:translateY(4px)}
.approval-row-leave-to{opacity:0;transform:translateX(-16px)}
.approval-row-leave-active{position:absolute;left:0;right:0}
.approval-row-move{transition:transform var(--app-motion-slow) var(--app-ease-out)}
.approval-list__skeleton{padding:var(--app-space-2) var(--app-space-4)}
.skeleton-row{display:flex;gap:var(--app-space-3);align-items:flex-start;height:64px;box-sizing:border-box;padding:var(--app-space-3) 0}
.skeleton-row__avatar{flex:none;width:28px;height:28px;border-radius:var(--app-radius-pill)}
.skeleton-row__lines{flex:1;display:grid;gap:var(--app-space-2)}
.skeleton-row__lines span{display:block;height:12px}
.approval-list__state,.approval-pane__empty{display:grid;justify-items:center;align-content:center;gap:var(--app-space-3);padding:var(--app-space-10) var(--app-space-4);color:var(--app-ink-2);text-align:center}
.approval-list__state p,.approval-pane__empty p{margin:0}
.approval-list__title{color:var(--app-ink);font-weight:500}
.approval-center__body.is-empty{grid-template-columns:1fr}
.approval-center__body.is-empty .approval-list{border-right:0;display:grid}
.approval-center__body.is-empty .approval-pane{display:none}
.approval-pane{position:relative;min-width:0;min-height:0;overflow:auto;display:flex;flex-direction:column}
.approval-pane__empty{flex:1;box-sizing:border-box}
.approval-pane-enter-active,.approval-pane-leave-active{transition:opacity var(--app-motion-fast) var(--app-ease-out)}
.approval-pane-enter-from,.approval-pane-leave-to{opacity:0}
.approval-pane-leave-active,.approval-row-leave-active{pointer-events:none}
.empty-glyph{display:grid;place-items:center;width:40px;height:40px;border:1px solid var(--app-line);border-radius:var(--app-radius-lg);background:var(--app-sidebar);color:var(--app-ink-2)}
@media (max-width:1280px){.approval-center__body{grid-template-columns:minmax(300px,340px) minmax(0,1fr)}}
@media (max-width:960px){
  .approval-center{overflow:auto}
  .approval-center__body{flex:none;grid-template-columns:1fr;min-height:0;overflow:clip}
  .approval-list{border-right:0;overflow:visible}
  .approval-pane{overflow:visible}
  .approval-center:not(.has-selection) .approval-pane{display:none}
  .approval-center.has-selection .approval-list,.approval-center.has-selection .approval-center__bar{display:none}
  .approval-center.has-selection .approval-center__body{margin-top:var(--app-space-4);margin-bottom:var(--app-space-4)}
  /* The scroller's own bottom padding would lift the sticky decision bar off the screen edge. */
  .approval-center.has-selection{padding-bottom:0}
}
@media (max-width:720px){
  .approval-center__tools{--app-control-h:44px}
}
@media (max-width:560px){
  .approval-center{padding:var(--app-space-4) var(--app-space-4) var(--app-space-8)}
  .approval-center__bar{flex-direction:column-reverse;align-items:stretch;gap:var(--app-space-2);border-bottom:0}
  .approval-center__tools{padding-bottom:0}
  .search{flex:1 1 0;width:auto;min-width:0}
  .approval-center__tabs{border-bottom:1px solid var(--app-line)}
  .approval-row{min-height:68px}
}
</style>
