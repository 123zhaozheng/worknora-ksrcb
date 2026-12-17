<script setup lang="ts">
import AppTabs from '@/components/AppTabs.vue'
import KxzIcon from '@/components/KxzIcon.vue'
// The shell's notification bell: the pending-approval count on a badge, and a
// popover where approvals can be decided inline (通过 / 驳回 with a reason).
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { atLeast, bankSpace, useBankMe, type ApprovalItem, type ApproveInput, type ShareRequest } from '@/api/bankSpace'
import PersonAvatar from '@/views/approvals/PersonAvatar.vue'
import { errorText, httpStatus, relativeTime } from '@/views/approvals/format'
import { trapDialogTab } from '@/composables/useCompactViewport'

type Tab = 'todo' | 'all'
type Row = ApprovalItem & { box: 'todo' | 'mine'; key: string }
type RowState = 'busy' | 'approved' | 'rejected'

const props = withDefaults(defineProps<{ compact?: boolean }>(), { compact: false })
const { t } = useI18n()
const route = useRoute()
const bankMe = useBankMe(), me = bankMe.me
const reduced = () => typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

// Badge: a single ink fade only when the pending count grows.
const count = computed(() => Math.max(0, me.value?.pending_approvals ?? 0))
const countText = computed(() => (count.value > 99 ? '99+' : String(count.value)))
const ringing = ref(false)
watch(() => me.value?.pending_approvals, (now, before) => {
  if (typeof now !== 'number' || typeof before !== 'number' || now === before) return
  if (now > before && !reduced()) { ringing.value = false; requestAnimationFrame(() => { ringing.value = true }) }
})
const bellLabel = computed(() => (count.value ? t('bankHome.bell.labelCount', { count: count.value }) : t('bankHome.bell.label')))

// ---- popover ----
const open = ref(false), tab = ref<Tab>('todo')
const trigger = ref<HTMLButtonElement | null>(null), panel = ref<HTMLElement | null>(null)
const pos = ref({ top: 0, left: 0 })
const narrow = ref(false)
let mq: MediaQueryList | undefined
const syncNarrow = () => { narrow.value = !!mq?.matches }
function place() {
  const r = trigger.value?.getBoundingClientRect()
  if (r) pos.value = { top: Math.round(r.bottom + 8), left: Math.max(12, Math.min(window.innerWidth - 428, Math.round(r.left))) }
}
function show() {
  place(); tab.value = count.value > 0 ? 'todo' : 'all'; open.value = true
  void load()
  void nextTick(() => { panel.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus({ preventScroll: true }) })
}
function close(restore = false) {
  if (!open.value) return
  open.value = false; discardEditor()
  if (restore) void nextTick(() => trigger.value?.focus({ preventScroll: true }))
}
const toggle = () => (open.value ? close(true) : show())
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && !e.defaultPrevented && !e.isComposing) {
    e.preventDefault(); e.stopPropagation()
    if (editing.value) cancelEditor()
    else close(true)
  }
  else if (e.key === 'Tab' && panel.value) trapDialogTab(e, panel.value, panel.value)
}
function onOutside(e: PointerEvent) {
  const target = e.target as Node | null
  if (!open.value || !target) return
  if (panel.value?.contains(target) || trigger.value?.contains(target)) return
  // TDesign messages raised from the panel live outside it; clicking them must not close it.
  if ((target as Element).closest?.('.t-message, .t-message__list')) return
  close()
}
watch(() => route.fullPath, () => close())

function pick(next: Tab) {
  if (tab.value === next) return
  tab.value = next
  discardEditor()
}

// ---- data ----
const todo = ref<ApprovalItem[]>([]), mine = ref<ApprovalItem[]>([])
const loading = ref(false), loaded = ref(false)
const todoFailed = ref(false), mineFailed = ref(false)
const failed = computed(() => tab.value === 'todo' ? todoFailed.value : todoFailed.value && mineFailed.value)
const partial = computed(() => tab.value === 'all' && todoFailed.value !== mineFailed.value)
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  loading.value = !loaded.value || todoFailed.value || mineFailed.value
  const [a, b] = await Promise.allSettled([bankSpace.approvals({ box: 'todo' }, c.signal), bankSpace.approvals({ box: 'mine' }, c.signal)])
  if (c.signal.aborted) return
  if (a.status === 'fulfilled') {
    todo.value = a.value.items || []
    const pending = a.value.counts?.todo
    if (me.value && typeof pending === 'number' && pending !== me.value.pending_approvals) me.value.pending_approvals = pending
  } else todo.value = []
  mine.value = b.status === 'fulfilled' ? b.value.items || [] : []
  todoFailed.value = a.status === 'rejected'
  mineFailed.value = b.status === 'rejected'
  loaded.value = true; loading.value = false
}
// The 待审批 label changes width with its count: keep the highlight under it.
const keyOf = (box: string, i: ApprovalItem) => `${box}:${i.kind}:${i.id}`
const pendingRows = computed<Row[]>(() => todo.value.filter(i => i.status === 'pending').map(i => ({ ...i, box: 'todo' as const, key: keyOf('todo', i) })))
const allRows = computed<Row[]>(() => {
  const seen = new Set<string>(), out: Row[] = []
  for (const [box, list] of [['todo', todo.value], ['mine', mine.value]] as const)
    for (const i of list) { const k = `${i.kind}:${i.id}`; if (!seen.has(k)) { seen.add(k); out.push({ ...i, box, key: keyOf(box, i) }) } }
  return out.sort((x, y) => (y.created_at || '').localeCompare(x.created_at || '')).slice(0, 30)
})
const rows = computed(() => (tab.value === 'todo' ? pendingRows.value : allRows.value))
const titleOf = (r: Row) => {
  if (r.kind !== 'registration') return r.title
  const name = r.applicant?.name || r.title, dept = r.applicant?.department_name
  return dept ? t('bankHome.bell.registrationJoin', { name, dept }) : t('bankHome.bell.registration', { name })
}
const linkOf = (r: Row) => ({ name: 'approvals', params: { kind: r.kind, id: r.id }, query: r.box === 'mine' ? { box: 'mine' } : {} })
const timeOf = (r: Row) => relativeTime(r.created_at, t)

// ---- inline decisions ----
const state = reactive<Record<string, RowState>>({})
const live = ref('')
const editing = ref<Row>()
const reason = ref('')
const invalid = ref(false)
const checking = ref(false)
const confirming = ref(false)
const preview = ref<ShareRequest>()
let detailCall: AbortController | undefined
function discardEditor() {
  detailCall?.abort()
  editing.value = preview.value = undefined
  checking.value = confirming.value = invalid.value = false
  reason.value = ''
}
function cancelEditor() {
  if (!editing.value || state[editing.value.key] === 'busy') return
  const row = panel.value?.querySelector('.row__reject, .row__preview')?.closest('.row')
  const action = confirming.value ? '.act--ink' : '.act--text'
  discardEditor()
  void nextTick(() => row?.querySelector<HTMLButtonElement>(action)?.focus({ preventScroll: true }))
}
function startReject(r: Row) {
  discardEditor()
  editing.value = r
  void nextTick(() => panel.value?.querySelector<HTMLInputElement>('.row__reject input')?.focus())
}
// Preserve the requested level, watermark and download binding. For shares,
// show the detail already required by approval before confirmation.
async function startApprove(r: Row) {
  if (r.kind === 'registration') return decide(r, 'approve')
  discardEditor()
  editing.value = r
  confirming.value = checking.value = true
  const controller = detailCall = new AbortController()
  try {
    const detail = await bankSpace.approval(r.kind, r.id, controller.signal)
    if (controller.signal.aborted) return
    if (detail.kind !== 'registration' && detail.kind === r.kind && detail.id === r.id && detail.status === 'pending') preview.value = detail
  } catch {
    // No fallback permissions. The reviewer must visit the approval detail.
  } finally {
    if (!controller.signal.aborted) {
      checking.value = false
      void nextTick(() => panel.value?.querySelector<HTMLElement>('.row__preview')?.focus())
    }
  }
}
async function decide(r: Row, action: 'approve' | 'reject') {
  if (state[r.key]) return
  const comment = reason.value.trim()
  if (action === 'reject' && !comment) {
    invalid.value = true
    panel.value?.querySelector<HTMLInputElement>('.row__reject input')?.focus()
    return
  }
  const body: ApproveInput = {}
  if (action === 'approve' && r.kind !== 'registration') {
    const d = preview.value
    if (!d || editing.value?.key !== r.key || d.kind !== r.kind || d.id !== r.id) return
    if (d.kind === 'plaza_publish' && !d.documents?.length) return
    body.level = d.level
    body.watermark = d.watermark
    body.allow_download = atLeast(d.level, 'download')
  }
  state[r.key] = 'busy'
  try {
    if (action === 'approve') await bankSpace.approve(r.kind, r.id, body)
    else await bankSpace.reject(r.kind, r.id, comment)
    const result = action === 'approve' ? 'approved' : 'rejected'
    state[r.key] = result
    live.value = titleOf(r) + ' · ' + t('bankHome.bell.' + result)
    if (editing.value?.key === r.key) discardEditor()
    // The last row may unmount with its panel. Refresh independently of the
    // animation and let the server determine the actual new badge count.
    setTimeout(() => {
      todo.value = todo.value.map(i => i.kind === r.kind && i.id === r.id ? { ...i, status: result } : i)
      void bankMe.refresh()
    }, reduced() ? 0 : 620)
  } catch (e) {
    delete state[r.key]
    const s = httpStatus(e)
    if (s === 409 || s === 404) { MessagePlugin.warning(t('bankHome.bell.conflict')); void load(); void bankMe.refresh() }
    else if (s === 403) MessagePlugin.error(t('bankHome.bell.denied'))
    else MessagePlugin.error(errorText(e, t('bankHome.bell.failed')))
  }
}
// Keep the body in place as a successful row leaves.
function onLeave(el: Element, done: () => void) {
  const node = el as HTMLElement
  if (reduced() || !node.dataset.decided) { done(); return }
  node.style.height = `${node.offsetHeight}px`
  void node.offsetHeight
  node.classList.add('row--leaving')
  node.style.height = '0px'
  let ended = false
  const end = () => { if (!ended) { ended = true; done() } }
  node.addEventListener('transitionend', (ev) => { if ((ev as TransitionEvent).propertyName === 'height') end() })
  setTimeout(end, 340)
}

// ---- keep the count fresh while the app is open ----
let poll: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  mq = window.matchMedia('(max-width: 720px)'); syncNarrow(); mq.addEventListener?.('change', syncNarrow)
  document.addEventListener('pointerdown', onOutside, true)
  window.addEventListener('resize', place)
  poll = setInterval(() => { if (document.visibilityState === 'visible' && me.value) void bankMe.refresh() }, 60000)
})
onBeforeUnmount(() => {
  call?.abort(); detailCall?.abort(); if (poll) clearInterval(poll)
  mq?.removeEventListener?.('change', syncNarrow)
  document.removeEventListener('pointerdown', onOutside, true)
  window.removeEventListener('resize', place)
})
</script>

<template>
  <div class="bell" :class="{ 'bell--compact': props.compact }">
    <button ref="trigger" type="button" class="bell__btn" :class="{ 'is-open': open }" :aria-label="bellLabel" :title="t('bankHome.bell.label')"
      aria-haspopup="dialog" :aria-expanded="open" @click="toggle" @pointerenter="!loaded && me && load()">
      <span class="bell__icon" :class="{ 'is-ringing': ringing }" @animationend="ringing = false"><KxzIcon name="notification" :active="open" size="18px" /></span>
      <span v-if="count" class="bell__badge" aria-hidden="true">{{ countText }}</span>
    </button>
    <span class="bell__live" role="status" aria-live="polite">{{ live }}</span>

    <Teleport to="body">
      <Transition name="bell-mask"><div v-if="open && narrow" class="bell-mask" aria-hidden="true" @click="close(true)" /></Transition>
      <Transition name="bell-pop">
        <section v-if="open" ref="panel" class="bell-panel" :class="{ 'bell-panel--sheet': narrow }" role="dialog" :aria-label="t('bankHome.bell.title')"
          :style="narrow ? undefined : { top: `${pos.top}px`, left: `${pos.left}px` }" @keydown="onKey">
          <header class="bell-panel__head">
            <h2>{{ t('bankHome.bell.title') }}</h2>
            <button type="button" class="bell-panel__close" aria-label="关闭通知" @click="close(true)">
              <KxzIcon name="close" size="16px" />
            </button>
          </header>
          <AppTabs automatic panel-id="bell-messages" :label="t('bankHome.bell.title')"
            :value="tab" @change="pick" :items="[
              { value: 'todo' as const, label: t('bankHome.bell.todo'), count: count ? countText : undefined, pending: true },
              { value: 'all' as const, label: t('bankHome.bell.all') }
            ]" />

          <div class="bell-panel__body" id="bell-messages" role="tabpanel" :aria-labelledby="'bell-messages-tab-' + tab">
            <ul v-if="loading" class="rows" aria-hidden="true">
              <li v-for="n in 3" :key="n" class="row row--skeleton"><span class="app-skeleton sk-avatar" /><span class="sk-lines"><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--short" /></span></li>
            </ul>
            <p v-else-if="failed" class="bell-panel__empty" role="alert">
              <KxzIcon name="error-circle" size="24px" />{{ t('bankHome.bell.loadFailed') }}
              <t-button variant="text" size="small" @click="load">{{ t('bankHome.bell.retry') }}</t-button>
            </p>
            <template v-else>
              <p v-if="partial" class="bell-panel__partial" role="alert">
                部分通知暂时无法加载
                <t-button variant="text" size="small" @click="load">{{ t('bankHome.bell.retry') }}</t-button>
              </p>
              <p v-else-if="!rows.length" class="bell-panel__empty">
                <KxzIcon :name="tab === 'todo' ? 'check-circle' : 'notification'" size="24px" />
                {{ t(tab === 'todo' ? 'bankHome.bell.emptyTodo' : 'bankHome.bell.emptyAll') }}
              </p>
              <TransitionGroup :key="tab" tag="ul" class="rows" :css="false" @leave="onLeave">
                <li v-for="r in rows" :key="r.key" class="row"
                  :data-decided="state[r.key] === 'approved' || state[r.key] === 'rejected' ? '1' : undefined">
                  <div class="row__main">
                    <PersonAvatar :name="r.applicant?.name || r.title" :size="32" />
                    <div class="row__text">
                      <RouterLink class="row__title" :to="linkOf(r)" :title="titleOf(r)" @click="close()">{{ titleOf(r) }}</RouterLink>
                      <span class="row__meta">
                        <span>{{ timeOf(r) }}</span>
                        <span>{{ t('bankSpace.kind.' + r.kind) }}</span>
                      </span>
                    </div>
                    <span v-if="tab === 'all'" class="row__status">{{ t('bankSpace.status.' + r.status) }}</span>
                  </div>
                  <template v-if="tab === 'todo'">
                    <div v-if="state[r.key] === 'approved' || state[r.key] === 'rejected'" class="row__actions">
                      <span class="row__check">
                        <KxzIcon :name="state[r.key] === 'approved' ? 'check' : 'close'" size="16px" active />
                        {{ t('bankHome.bell.' + state[r.key]) }}
                      </span>
                    </div>
                    <div v-else-if="editing?.key === r.key && confirming" class="row__preview" tabindex="-1">
                      <p v-if="checking" role="status">正在核对申请权限…</p>
                      <p v-else-if="preview">
                        申请权限：{{ t('bankSpace.level.' + preview.level) }} · {{ preview.watermark ? '预览加水印' : '不加水印' }} ·
                        {{ atLeast(preview.level, 'download') ? '允许下载' : '不允许下载' }}
                      </p>
                      <RouterLink v-else :to="linkOf(r)" @click="close()">无法核对权限，请前往审批中心查看</RouterLink>
                      <div v-if="preview?.kind === 'plaza_publish'" class="row__batch">
                        <template v-if="preview.documents?.length">
                          <strong>{{ t('bankShare.dialog.batchScope') }} · {{ preview.documents.length }}</strong>
                          <ul>
                            <li v-for="doc in preview.documents" :key="doc.id">
                              {{ doc.title }}
                              <small>{{ t('bankShare.dialog.version', { revision: doc.revision, date: new Date(doc.updated_at).toLocaleString() }) }}</small>
                            </li>
                          </ul>
                        </template>
                        <span v-else>{{ t('bankShare.dialog.legacyPending') }}</span>
                      </div>
                      <div class="row__actions">
                        <button type="button" class="act act--text" :disabled="state[r.key] === 'busy'" @click="cancelEditor">{{ t('bankHome.bell.cancel') }}</button>
                        <button v-if="preview && (preview.kind !== 'plaza_publish' || !!preview.documents?.length)" type="button" class="act act--ink" :disabled="state[r.key] === 'busy'" @click="decide(r, 'approve')">确认通过</button>
                      </div>
                    </div>
                    <form v-else-if="editing?.key === r.key" class="row__reject is-open" novalidate @submit.prevent="decide(r, 'reject')">
                      <label for="bell-reason">驳回理由</label>
                      <input id="bell-reason" v-model="reason" required maxlength="200" :placeholder="t('bankHome.bell.rejectPlaceholder')"
                        :disabled="state[r.key] === 'busy'" :aria-invalid="invalid" :aria-describedby="invalid ? 'bell-reason-error' : undefined"
                        @input="invalid = false" />
                      <span v-if="invalid" id="bell-reason-error" class="row__error" role="alert">{{ t('bankHome.bell.rejectNeeded') }}</span>
                      <div class="row__actions">
                        <button type="button" class="act act--text" :disabled="state[r.key] === 'busy'" @click="cancelEditor">{{ t('bankHome.bell.cancel') }}</button>
                        <button type="submit" class="act act--ink" :disabled="state[r.key] === 'busy'">{{ t('bankHome.bell.confirm') }}</button>
                      </div>
                    </form>
                    <div v-else class="row__actions">
                      <button type="button" class="act act--text" :disabled="state[r.key] === 'busy'" @click="startReject(r)">{{ t('bankHome.bell.reject') }}</button>
                      <button type="button" class="act act--ink" :disabled="state[r.key] === 'busy'" @click="startApprove(r)">{{ t('bankHome.bell.approve') }}</button>
                    </div>
                    <span v-if="state[r.key] === 'busy'" class="row__busy" role="status">处理中</span>
                  </template>
                </li>
              </TransitionGroup>
            </template>
          </div>

          <footer class="bell-panel__foot">
            <RouterLink :to="{ name: 'approvals' }" class="bell-panel__center" @click="close()">{{ t('bankHome.bell.openCenter') }}<KxzIcon name="arrow-right" size="16px" /></RouterLink>
          </footer>
        </section>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.bell { position: relative; display: inline-flex; }
.bell__btn, .bell-panel__close {
  position: relative;
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--kx-sub);
  cursor: pointer;
  transition: background var(--app-motion-instant) var(--kx-ease), color var(--app-motion-instant) var(--kx-ease);
}
.bell__btn:hover, .bell__btn.is-open, .bell-panel__close:hover { background: var(--kx-hover); color: var(--kx-ink); }
.bell__btn:focus-visible, .bell-panel :is(button,a):focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.bell--compact .bell__btn { width: 44px; height: 44px; }
.bell__icon { display: grid; }
.bell__icon.is-ringing { animation: bell-ink var(--app-motion-fast) var(--kx-ease); }
@keyframes bell-ink { from { opacity: .6; } }
.bell__badge {
  position: absolute;
  top: -1px;
  right: -1px;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  box-sizing: border-box;
  border-radius: var(--app-radius-counter);
  background: var(--kx-warn);
  color: var(--kx-paper);
  font: 600 var(--app-text-xs)/16px var(--kx-font);
  font-variant-numeric: tabular-nums;
  box-shadow: 0 0 0 2px var(--kx-paper);
  pointer-events: none;
}
.bell__live { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.bell-panel {
  position: fixed;
  z-index: var(--z-popover);
  display: flex;
  flex-direction: column;
  box-sizing: border-box;
  width: min(416px, 100vw - 24px);
  max-height: min(508px, 100vh - 88px);
  background: var(--kx-paper);
  border: 1px solid var(--kx-line);
  border-radius: var(--app-radius-xl);
  box-shadow: var(--kx-shadow);
  color: var(--kx-ink);
  font: 400 var(--app-text-base)/20px var(--kx-font);
  overflow: hidden;
}
.bell-panel--sheet { top: 64px; left: 12px; max-height: calc(100vh - 76px); }
.bell-mask { position: fixed; inset: 0; z-index: var(--z-popover); background: #17191452; }
.bell-pop-enter-active, .bell-mask-enter-active { transition: opacity var(--app-motion-base) var(--kx-ease), transform var(--app-motion-base) var(--kx-ease); }
.bell-pop-leave-active, .bell-mask-leave-active { transition: opacity var(--app-motion-instant) var(--kx-ease), transform var(--app-motion-instant) var(--kx-ease); }
.bell-pop-enter-from { transform: translateY(6px); }
.bell-pop-leave-to { transform: translateY(4px); }
.bell-pop-enter-from, .bell-pop-leave-to, .bell-mask-enter-from, .bell-mask-leave-to { opacity: 0; }
.bell-panel__head { display: flex; flex: none; align-items: center; justify-content: space-between; padding: 12px 16px 4px; }
.bell-panel h2 { margin: 0; font: 600 var(--app-text-lg)/24px var(--kx-font); }
.bell-panel :deep(.app-tabs) { column-gap: 24px; padding-inline: 16px; }
.bell-panel :deep(.app-tabs__item) { min-height: 36px; font-size: var(--app-text-sm); line-height: 20px; }
.bell-panel :deep(.app-tabs__item[aria-selected=true]) { color: var(--kx-jade); }
.bell-panel :deep(.app-tabs__marker) { background: var(--kx-jade); }
.bell-panel__body { min-height: 0; overflow: auto; overscroll-behavior: contain; }
.bell-panel__empty {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 168px;
  margin: 0;
  padding: 24px 16px;
  gap: 8px;
  color: var(--kx-sub);
}
.bell-panel__partial { margin: 8px 16px; color: var(--kx-warn); }
.rows { margin: 0; padding: 0; list-style: none; }
.row { position: relative; box-sizing: border-box; padding: 16px; }
.row + .row { border-top: 1px solid var(--kx-line); }
.row--leaving {
  overflow: hidden;
  opacity: 0;
  padding-block: 0;
  transition: opacity var(--app-motion-fast) var(--kx-ease), height var(--app-motion-base) var(--kx-ease) var(--app-motion-fast), padding var(--app-motion-base) var(--kx-ease) var(--app-motion-fast);
}
.row__main, .row--skeleton { display: flex; align-items: flex-start; gap: 12px; }
.row__text { flex: 1; min-width: 0; }
.row__title { color: inherit; font-weight: 500; overflow-wrap: anywhere; text-decoration: none; }
.row__title:hover, .bell-panel__center:hover { text-decoration: underline; text-underline-offset: 3px; }
.row__meta { display: flex; flex-wrap: wrap; gap: 4px 8px; margin-top: 2px; color: var(--kx-note); font: 400 var(--app-text-xs)/18px var(--kx-font); }
.row__status { flex: none; color: var(--kx-sub); font: 500 var(--app-text-xs)/18px var(--kx-font); }
.row__batch { margin-top: 8px; font-size: var(--app-text-sm); overflow-wrap: anywhere; }
.row__batch ul { margin: 4px 0; padding: 0; max-height: 144px; overflow: auto; list-style: none; }
.row__batch li { padding: 6px 0; border-top: 1px solid var(--app-line); }
.row__batch small { display: block; color: var(--kx-sub); }
.row__actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 8px; }
.act, .row__check {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 32px;
  padding: 0 12px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-sm);
  background: var(--kx-paper);
  color: var(--kx-ink);
  font: 500 var(--app-text-sm)/20px var(--kx-font);
}
.act { cursor: pointer; transition: background-color var(--app-motion-instant) var(--kx-ease), transform var(--app-motion-instant) var(--kx-ease); }
.act--text:enabled:hover { background: var(--kx-hover); }
.act--ink { background: var(--kx-ink); color: var(--kx-paper); border-color: var(--kx-ink); }
.act:enabled:active { transform: translateY(1px) scale(.985); transition-duration: var(--app-motion-press); }
.act:disabled { opacity: .45; cursor: default; }
.row__check { gap: 4px; border: 0; color: var(--kx-jade); }
.row__reject, .row__preview {
  margin: 12px 0 0 44px;
  color: var(--kx-sub);
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  animation: reveal var(--app-motion-base) var(--kx-ease);
}
@keyframes reveal { from { opacity: 0; transform: translateY(4px); } }
.row__preview p { margin: 0; }
.row__preview a { color: var(--kx-key); }
.row__reject input {
  display: block;
  box-sizing: border-box;
  margin-top: 4px;
  padding: 0 12px;
  width: 100%;
  height: 36px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-lg);
  background: var(--kx-paper);
  color: var(--kx-ink);
  font: 400 var(--app-text-base)/22px var(--kx-font);
}
.row__reject input:focus { border-color: var(--kx-key); outline: none; box-shadow: var(--app-field-focus); }
.row__reject input[aria-invalid=true] { border-color: var(--kx-bad); }
.row__error { display: block; color: var(--kx-bad); margin-top: 4px; font: 400 var(--app-text-xs)/18px var(--kx-font); }
.row__busy { position: absolute; left: 16px; bottom: 22px; color: var(--kx-note); font: 400 var(--app-text-xs)/18px var(--kx-font); }
.sk-avatar { width: 32px; height: 32px; border-radius: 50%; }
.sk-lines { display: grid; flex: 1; gap: 8px; }
.sk-line { width: 88%; height: 12px; border-radius: var(--app-radius-sm); }
.sk-line--short { width: 56%; }
.bell-panel__foot { display: grid; flex: none; box-sizing: border-box; height: 48px; border-top: 1px solid var(--kx-line); }
.bell-panel__center {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--kx-sub);
  font: 500 var(--app-text-sm)/20px var(--kx-font);
  text-decoration: none;
}
.bell-panel .bell-panel__center:focus-visible { outline-offset: -3px; }
@media (max-width: 720px) {
  .row__reject, .row__preview { margin-left: 0; }
}
@media (max-width: 720px), (pointer: coarse) {
  .act, .bell-panel__close, .bell-panel :deep(.app-tabs__item), .row__reject input { min-height: 44px; }
  .bell-panel__close { width: 44px; }
}
</style>
