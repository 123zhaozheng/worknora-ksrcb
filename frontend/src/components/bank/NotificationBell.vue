<script setup lang="ts">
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
type RowState = 'busy' | 'approved' | 'rejected' | 'error'

const props = withDefaults(defineProps<{ compact?: boolean }>(), { compact: false })
const { t } = useI18n()
const route = useRoute()
const bankMe = useBankMe(), me = bankMe.me
const reduced = () => typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

// ---- badge: pops when the number changes, the bell swings once when it grows ----
const count = computed(() => Math.max(0, me.value?.pending_approvals ?? 0))
const countText = computed(() => (count.value > 99 ? '99+' : String(count.value)))
const bump = ref(0), ringing = ref(false)
watch(() => me.value?.pending_approvals, (now, before) => {
  if (typeof now !== 'number' || typeof before !== 'number' || now === before) return
  bump.value++
  if (now > before && !reduced()) { ringing.value = false; requestAnimationFrame(() => { ringing.value = true }) }
})
const bellLabel = computed(() => (count.value ? t('bankHome.bell.labelCount', { count: count.value }) : t('bankHome.bell.label')))

// ---- popover ----
const open = ref(false), tab = ref<Tab>('todo')
const trigger = ref<HTMLButtonElement | null>(null), panel = ref<HTMLElement | null>(null)
const pos = ref({ top: 0, right: 0 })
const narrow = ref(false)
let mq: MediaQueryList | undefined
const syncNarrow = () => { narrow.value = !!mq?.matches }
function place() {
  const r = trigger.value?.getBoundingClientRect()
  if (r) pos.value = { top: Math.round(r.bottom + 8), right: Math.max(8, Math.min(window.innerWidth - 388, Math.round(window.innerWidth - r.right))) }
}
function show() {
  place(); tab.value = count.value > 0 ? 'todo' : 'all'; open.value = true
  void load()
  void nextTick(() => { panel.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus({ preventScroll: true }); measureThumb(false) })
}
function close(restore = false) {
  if (!open.value) return
  open.value = false; rejecting.value = ''
  if (restore) void nextTick(() => trigger.value?.focus({ preventScroll: true }))
}
const toggle = () => (open.value ? close(true) : show())
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && !e.defaultPrevented) { e.preventDefault(); e.stopPropagation(); close(true) }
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

// ---- segmented 待审批 / 全部 with a sliding highlight ----
const seg = ref<HTMLElement | null>(null)
const thumb = ref({ x: 0, w: 0, ready: false })
function measureThumb(animate = true) {
  const el = seg.value?.querySelector<HTMLElement>('[aria-selected="true"]')
  if (!el) return
  thumb.value = { x: el.offsetLeft, w: el.offsetWidth, ready: animate || thumb.value.ready }
  if (!animate) requestAnimationFrame(() => { thumb.value = { ...thumb.value, ready: true } })
}
function pick(next: Tab) { if (tab.value === next) return; tab.value = next; rejecting.value = ''; void nextTick(() => measureThumb()) }
function onSegKey(e: KeyboardEvent) {
  if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
  e.preventDefault(); pick(tab.value === 'todo' ? 'all' : 'todo')
  void nextTick(() => seg.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus())
}

// ---- data ----
const todo = ref<ApprovalItem[]>([]), mine = ref<ApprovalItem[]>([])
const loading = ref(false), failed = ref(false), loaded = ref(false)
let call: AbortController | undefined
async function load() {
  call?.abort()
  const c = call = new AbortController()
  loading.value = !loaded.value; failed.value = false
  const [a, b] = await Promise.allSettled([bankSpace.approvals({ box: 'todo' }, c.signal), bankSpace.approvals({ box: 'mine' }, c.signal)])
  if (c.signal.aborted) return
  if (a.status === 'fulfilled') {
    todo.value = a.value.items || []
    const pending = a.value.counts?.todo
    if (me.value && typeof pending === 'number' && pending !== me.value.pending_approvals) me.value.pending_approvals = pending
  }
  if (b.status === 'fulfilled') mine.value = b.value.items || []
  failed.value = a.status === 'rejected' && b.status === 'rejected'
  loaded.value = true; loading.value = false
}
// The 待审批 label changes width with its count: keep the highlight under it.
watch([count, loading], () => { if (open.value) void nextTick(() => measureThumb()) })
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
const shaking = reactive<Record<string, boolean>>({})
const drafts = reactive<Record<string, string>>({})
const invalid = reactive<Record<string, boolean>>({})
const rejecting = ref('')
const live = ref('')
function startReject(r: Row) {
  rejecting.value = rejecting.value === r.key ? '' : r.key
  if (rejecting.value) void nextTick(() => panel.value?.querySelector<HTMLInputElement>(`[data-reject="${r.key}"] input`)?.focus())
}
function cancelReject(e?: KeyboardEvent) {
  e?.stopPropagation()
  const opener = panel.value?.querySelector<HTMLButtonElement>('.row__actions button[aria-expanded="true"]')
  rejecting.value = ''
  void nextTick(() => opener?.focus({ preventScroll: true }))
}
// Restart the shake even when it is already showing.
function nudge(key: string) { shaking[key] = false; requestAnimationFrame(() => { shaking[key] = true }) }
const stopShake = (key: string, e: AnimationEvent) => { if (e.animationName.includes('shake')) shaking[key] = false }
async function decide(r: Row, action: 'approve' | 'reject') {
  if (state[r.key] === 'busy' || state[r.key] === 'approved' || state[r.key] === 'rejected') return
  const comment = (drafts[r.key] || '').trim()
  if (action === 'reject' && !comment) {
    nudge(r.key + ':input'); invalid[r.key] = true
    panel.value?.querySelector<HTMLInputElement>(`[data-reject="${r.key}"] input`)?.focus()
    return
  }
  state[r.key] = 'busy'
  try {
    if (action === 'approve') {
      let body: ApproveInput = {}
      // Share requests are approved at the level and watermark that were requested.
      if (r.kind !== 'registration') {
        const d = await bankSpace.approval(r.kind, r.id) as ShareRequest
        body = { level: d.level, watermark: d.watermark, allow_download: atLeast(d.level, 'download') }
      }
      await bankSpace.approve(r.kind, r.id, body)
    } else await bankSpace.reject(r.kind, r.id, comment)
    state[r.key] = action === 'approve' ? 'approved' : 'rejected'
    live.value = `${titleOf(r)} · ${t(action === 'approve' ? 'bankHome.bell.approved' : 'bankHome.bell.rejected')}`
    rejecting.value = ''
    // Let the check settle, then the row collapses (the leave hook) and the badge counts down.
    setTimeout(() => {
      todo.value = todo.value.map(i => (i.kind === r.kind && i.id === r.id ? { ...i, status: action === 'approve' ? 'approved' : 'rejected' } : i))
    }, reduced() ? 0 : 620)
  } catch (e) {
    delete state[r.key]
    nudge(r.key)
    const s = httpStatus(e)
    if (s === 409 || s === 404) { MessagePlugin.warning(t('bankHome.bell.conflict')); void load(); void bankMe.refresh() }
    else if (s === 403) MessagePlugin.error(t('bankHome.bell.denied'))
    else MessagePlugin.error(errorText(e, t('bankHome.bell.failed')))
  }
}
// Row collapse: measured height → 0, then the count decrements.
function onLeave(el: Element, done: () => void) {
  const node = el as HTMLElement
  const finish = () => {
    done()
    if (!node.dataset.decided) return
    if (me.value && me.value.pending_approvals > 0) me.value.pending_approvals -= 1
    // Then confirm against the server (another approver may have acted meanwhile).
    setTimeout(() => { void bankMe.refresh() }, 4000)
  }
  if (reduced()) { finish(); return }
  node.style.height = `${node.offsetHeight}px`
  void node.offsetHeight
  node.classList.add('row--leaving')
  node.style.height = '0px'
  let ended = false
  const end = () => { if (!ended) { ended = true; finish() } }
  node.addEventListener('transitionend', (ev) => { if ((ev as TransitionEvent).propertyName === 'height') end() })
  setTimeout(end, 600)
}

// ---- keep the count fresh while the app is open ----
let poll: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  mq = window.matchMedia('(max-width: 480px)'); syncNarrow(); mq.addEventListener?.('change', syncNarrow)
  document.addEventListener('pointerdown', onOutside, true)
  window.addEventListener('resize', place)
  poll = setInterval(() => { if (document.visibilityState === 'visible' && me.value) void bankMe.refresh() }, 60000)
})
onBeforeUnmount(() => {
  call?.abort(); if (poll) clearInterval(poll)
  mq?.removeEventListener?.('change', syncNarrow)
  document.removeEventListener('pointerdown', onOutside, true)
  window.removeEventListener('resize', place)
})
</script>

<template>
  <div class="bell" :class="{ 'bell--compact': props.compact }">
    <button ref="trigger" type="button" class="bell__btn" :class="{ 'is-open': open }" :aria-label="bellLabel" :title="t('bankHome.bell.label')"
      aria-haspopup="dialog" :aria-expanded="open" @click="toggle" @pointerenter="!loaded && me && load()">
      <span class="bell__icon" :class="{ 'is-ringing': ringing }" @animationend="ringing = false"><t-icon name="notification" size="20px" /></span>
      <span v-if="count" :key="bump" class="bell__badge" :class="{ 'app-count-bump': bump > 0 }" aria-hidden="true">{{ countText }}</span>
    </button>
    <span class="bell__live" role="status" aria-live="polite">{{ live }}</span>

    <Teleport to="body">
      <Transition name="bell-mask"><div v-if="open && narrow" class="bell-mask" aria-hidden="true" @click="close(true)" /></Transition>
      <Transition name="bell-pop">
        <section v-if="open" ref="panel" class="bell-panel" :class="{ 'bell-panel--sheet': narrow }" role="dialog" :aria-label="t('bankHome.bell.title')"
          :style="narrow ? undefined : { top: `${pos.top}px`, right: `${pos.right}px` }" @keydown="onKey">
          <header class="bell-panel__head">
            <h2>{{ t('bankHome.bell.title') }}</h2>
            <div ref="seg" class="seg" role="tablist" :aria-label="t('bankHome.bell.title')" @keydown="onSegKey">
              <span class="seg__thumb" :class="{ 'is-ready': thumb.ready }" :style="{ width: `${thumb.w}px`, transform: `translateX(${thumb.x}px)` }" aria-hidden="true" />
              <button type="button" role="tab" :aria-selected="tab === 'todo'" :tabindex="tab === 'todo' ? 0 : -1" @click="pick('todo')">
                {{ t('bankHome.bell.todo') }}<span v-if="count" :key="bump" class="seg__count" :class="{ 'app-count-bump': bump > 0 }">{{ countText }}</span>
              </button>
              <button type="button" role="tab" :aria-selected="tab === 'all'" :tabindex="tab === 'all' ? 0 : -1" @click="pick('all')">{{ t('bankHome.bell.all') }}</button>
            </div>
            <button v-if="narrow" type="button" class="bell-panel__close" :aria-label="t('bankHome.bell.cancel')" @click="close(true)"><t-icon name="close" size="18px" /></button>
          </header>

          <div class="bell-panel__body" role="tabpanel">
            <ul v-if="loading" class="rows" aria-hidden="true">
              <li v-for="n in 3" :key="n" class="row row--skeleton"><span class="app-skeleton sk-avatar" /><span class="sk-lines"><span class="app-skeleton sk-line" /><span class="app-skeleton sk-line sk-line--short" /></span></li>
            </ul>
            <p v-else-if="failed" class="bell-panel__empty"><t-icon name="error-circle" size="16px" />{{ t('bankHome.bell.loadFailed') }}<t-button variant="text" size="small" @click="load">{{ t('bankHome.bell.retry') }}</t-button></p>
            <p v-else-if="!rows.length" class="bell-panel__empty"><t-icon :name="tab === 'todo' ? 'check-circle' : 'notification'" size="16px" />{{ t(tab === 'todo' ? 'bankHome.bell.emptyTodo' : 'bankHome.bell.emptyAll') }}</p>
            <TransitionGroup v-else :key="tab" tag="ul" class="rows" :css="false" @leave="onLeave">
              <li v-for="(r, i) in rows" :key="r.key" class="row" :style="{ '--i': Math.min(i, 8) }" :data-decided="state[r.key] === 'approved' || state[r.key] === 'rejected' ? '1' : undefined"
                :class="{ 'row--done': state[r.key] === 'approved' || state[r.key] === 'rejected', 'row--rejecting': rejecting === r.key }">
                <div class="row__main" :class="{ 'is-shaking': shaking[r.key] }" @animationend.self="stopShake(r.key, $event)">
                  <PersonAvatar :name="r.applicant?.name || r.title" :size="32" />
                  <div class="row__text">
                    <RouterLink class="row__title" :to="linkOf(r)" :title="titleOf(r)" @click="close()">{{ titleOf(r) }}</RouterLink>
                    <span class="row__meta">
                      <span>{{ timeOf(r) }}</span>
                      <span class="row__kind">{{ t(`bankSpace.kind.${r.kind}`) }}</span>
                      <span v-if="tab === 'all'" class="row__status" :class="`row__status--${r.status}`">{{ t(`bankSpace.status.${r.status}`) }}</span>
                    </span>
                  </div>
                  <div v-if="tab === 'todo'" class="row__actions">
                    <template v-if="state[r.key] === 'approved' || state[r.key] === 'rejected'">
                      <span class="row__check" :class="`row__check--${state[r.key]}`" role="img" :aria-label="t(`bankHome.bell.${state[r.key]}`)">
                        <svg viewBox="0 0 20 20" aria-hidden="true"><path v-if="state[r.key] === 'approved'" d="M5 10.5l3.2 3.2L15 6.8" pathLength="1" /><path v-else d="M6.5 6.5l7 7M13.5 6.5l-7 7" pathLength="1" /></svg>
                      </span>
                    </template>
                    <template v-else>
                      <button type="button" class="act act--text" :aria-expanded="rejecting === r.key" :disabled="state[r.key] === 'busy'" @click="startReject(r)">{{ t('bankHome.bell.reject') }}</button>
                      <button type="button" class="act act--ink" :class="{ 'is-busy': state[r.key] === 'busy' && rejecting !== r.key }" :disabled="state[r.key] === 'busy'" @click="decide(r, 'approve')">
                        <span class="act__label">{{ t('bankHome.bell.approve') }}</span><span class="act__spin" aria-hidden="true" />
                      </button>
                    </template>
                  </div>
                </div>
                <div v-if="tab === 'todo'" class="row__reject" :class="{ 'is-open': rejecting === r.key }">
                  <form class="row__reject-inner" :data-reject="r.key" :inert="rejecting !== r.key"
                    @keydown.esc.prevent="cancelReject($event)" @submit.prevent="decide(r, 'reject')">
                    <div class="row__reject-field" :class="{ 'is-shaking': shaking[r.key + ':input'] }" @animationend.self="stopShake(r.key + ':input', $event)">
                      <t-input v-model="drafts[r.key]" size="small" :maxlength="200" :placeholder="t('bankHome.bell.rejectPlaceholder')" :aria-label="t('bankHome.bell.rejectPlaceholder')"
                        :status="invalid[r.key] && !(drafts[r.key] || '').trim() ? 'error' : 'default'" @enter="decide(r, 'reject')" />
                    </div>
                    <button type="submit" class="act act--ink" :class="{ 'is-busy': state[r.key] === 'busy' }" :disabled="state[r.key] === 'busy'"><span class="act__label">{{ t('bankHome.bell.confirm') }}</span><span class="act__spin" aria-hidden="true" /></button>
                    <button type="button" class="act act--text" @click="cancelReject()">{{ t('bankHome.bell.cancel') }}</button>
                  </form>
                </div>
              </li>
            </TransitionGroup>
          </div>

          <footer class="bell-panel__foot">
            <RouterLink :to="{ name: 'approvals' }" class="bell-panel__center" @click="close()">{{ t('bankHome.bell.openCenter') }}<t-icon name="arrow-right" size="14px" /></RouterLink>
          </footer>
        </section>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.bell{position:relative;display:inline-flex}
.bell__btn{position:relative;display:grid;place-items:center;width:36px;height:36px;padding:0;border:0;border-radius:var(--app-radius-md);background:transparent;color:var(--app-ink-2);cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.bell__btn:hover,.bell__btn.is-open{background:var(--app-hover);color:var(--app-ink)}
.bell__btn:active{transform:scale(.94)}
.bell__btn:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.bell--compact .bell__btn{width:44px;height:44px}
.bell__icon{display:grid;transform-origin:50% 3px}
.bell__icon.is-ringing{animation:bell-swing calc(var(--app-motion-slow) * 3) var(--app-ease-out) 1}
@keyframes bell-swing{0%{transform:rotate(0)}14%{transform:rotate(14deg)}30%{transform:rotate(-11deg)}46%{transform:rotate(7deg)}62%{transform:rotate(-4deg)}78%{transform:rotate(2deg)}100%{transform:rotate(0)}}
.bell__badge{position:absolute;top:3px;right:1px;min-width:16px;height:16px;padding:0 4px;box-sizing:border-box;border-radius:var(--app-radius-pill);background:var(--app-badge);color:var(--td-font-white-1);font-size:var(--app-text-2xs);font-weight:600;line-height:16px;text-align:center;font-variant-numeric:tabular-nums;box-shadow:0 0 0 2px var(--app-bg);pointer-events:none}
.bell--compact .bell__badge{top:7px;right:6px}
.bell__live{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}

.bell-panel{position:fixed;z-index:var(--z-popover);display:flex;flex-direction:column;box-sizing:border-box;width:380px;max-width:calc(100vw - 16px);max-height:min(560px,calc(100vh - 80px));background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);box-shadow:var(--app-elev-3);color:var(--app-ink);transform-origin:top left;overflow:hidden}
.bell-panel--sheet{inset:0 0 auto 0;width:auto;max-width:none;max-height:86vh;border-top:0;border-radius:0 0 var(--app-radius-xl) var(--app-radius-xl);transform-origin:top center}
.bell-pop-enter-active{transition:opacity var(--app-motion-base) var(--app-ease-out),transform var(--app-motion-slow) var(--app-ease-spring)}
.bell-pop-leave-active{transition:opacity var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-fast) var(--app-ease-out)}
.bell-pop-enter-from{opacity:0;transform:scale(.92)}
.bell-pop-leave-to{opacity:0;transform:scale(.97)}
.bell-panel--sheet.bell-pop-enter-from,.bell-panel--sheet.bell-pop-leave-to{opacity:1;transform:translateY(-100%)}
.bell-panel--sheet.bell-pop-enter-active{transition:transform var(--app-motion-slow) var(--app-ease-out)}
.bell-mask{position:fixed;inset:0;z-index:calc(var(--z-popover) - 1);background:color-mix(in srgb,var(--td-gray-color-14) 30%,transparent)}
.bell-mask-enter-active,.bell-mask-leave-active{transition:opacity var(--app-motion-base) var(--app-ease-out)}
.bell-mask-enter-from,.bell-mask-leave-to{opacity:0}

.bell-panel__head{display:flex;align-items:center;gap:var(--app-space-3);padding:var(--app-space-3) var(--app-space-3) var(--app-space-3) var(--app-space-4);border-bottom:1px solid var(--app-line)}
.bell-panel__head h2{flex:1;margin:0;font-size:var(--app-text-lg);font-weight:600;line-height:1.4}
.bell-panel__close{display:grid;place-items:center;width:44px;height:44px;margin:calc(-1 * var(--app-space-2)) calc(-1 * var(--app-space-1)) calc(-1 * var(--app-space-2)) 0;padding:0;border:0;border-radius:var(--app-radius-md);background:transparent;color:var(--app-ink-2);cursor:pointer}
.seg{position:relative;display:inline-flex;padding:2px;border-radius:var(--app-radius-pill);background:var(--app-hover)}
.seg__thumb{position:absolute;top:2px;bottom:2px;left:0;border-radius:var(--app-radius-pill);background:var(--app-surface);box-shadow:var(--app-elev-1),0 0 0 1px var(--app-line)}
.seg__thumb.is-ready{transition:transform var(--app-motion-base) var(--app-ease-spring),width var(--app-motion-base) var(--app-ease-out)}
.seg button{position:relative;z-index:1;display:inline-flex;align-items:center;gap:6px;height:28px;padding:0 var(--app-space-3);border:0;border-radius:var(--app-radius-pill);background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-md);font-weight:500;cursor:pointer;transition:color var(--app-motion-fast) var(--app-ease-out)}
.seg button[aria-selected="true"]{color:var(--app-ink)}
.seg button:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
.seg__count{display:inline-block;color:var(--app-badge);font-weight:600;font-variant-numeric:tabular-nums}

.bell-panel__body{flex:1;min-height:0;overflow-y:auto;overscroll-behavior:contain}
.rows{margin:0;padding:0;list-style:none}
.row{position:relative;overflow:hidden;animation:bell-row-in var(--app-motion-slow) var(--app-ease-out) backwards;animation-delay:calc(var(--i,0) * var(--app-stagger-step) + var(--app-motion-instant))}
.row+.row{border-top:1px solid var(--app-line)}
.row--leaving{opacity:0;border-color:transparent;transition:height var(--app-motion-slow) var(--app-ease-in-out),opacity var(--app-motion-base) var(--app-ease-out)}
@keyframes bell-row-in{from{opacity:0;transform:translateY(6px)}}
.row__main{display:flex;align-items:center;gap:var(--app-space-3);min-height:64px;padding:var(--app-space-3) var(--app-space-3) var(--app-space-3) var(--app-space-4);box-sizing:border-box;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.row__main:hover{background:color-mix(in srgb,var(--app-hover) 55%,transparent)}
.row--done .row__main{animation:app-flash calc(var(--app-motion-slow) * 3) var(--app-ease-out) 1}
.row__text{flex:1;min-width:0;display:grid;gap:2px}
.row__title{min-width:0;overflow:hidden;color:var(--app-ink);font-size:var(--app-text-base);font-weight:600;line-height:1.45;text-decoration:none;text-overflow:ellipsis;white-space:nowrap}
.row__title:hover{text-decoration:underline;text-underline-offset:3px;text-decoration-color:var(--app-line-strong)}
.row__title:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:1px;border-radius:var(--app-radius-xs)}
.row__meta{display:flex;align-items:center;gap:var(--app-space-2);min-width:0;overflow:hidden;color:var(--app-ink-3);font-size:var(--app-text-sm);white-space:nowrap}
.row__kind{padding:0 6px;border:1px solid var(--app-line-strong);border-radius:var(--app-radius-xs);color:var(--app-ink-2);font-size:var(--app-text-xs);line-height:16px}
.row__status{color:var(--app-ink-2);font-weight:500}
.row__status--pending{color:var(--app-status-pending)}
.row__status--rejected{color:var(--app-status-danger)}
.row__status--withdrawn{color:var(--app-ink-3)}
.row__actions{flex:none;display:flex;align-items:center;gap:2px}
.act{position:relative;display:inline-flex;align-items:center;justify-content:center;flex:none;height:28px;min-width:48px;padding:0 var(--app-space-3);box-sizing:border-box;border:0;border-radius:var(--app-radius-md);font:inherit;font-size:var(--app-text-md);font-weight:500;cursor:pointer;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.act:active:not(:disabled){transform:scale(.95)}
.act:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.act:disabled{cursor:default}
.act--ink{background:var(--app-ink);color:var(--app-surface)}
.act--ink:hover:not(:disabled){background:color-mix(in srgb,var(--app-ink) 84%,var(--app-surface))}
.act--text{background:transparent;color:var(--app-ink-2)}
.act--text:hover:not(:disabled),.act--text[aria-expanded="true"]{background:var(--app-hover);color:var(--app-ink)}
.act__label{transition:opacity var(--app-motion-fast) var(--app-ease-out)}
.act__spin{position:absolute;width:12px;height:12px;box-sizing:border-box;border:2px solid color-mix(in srgb,var(--app-surface) 30%,transparent);border-top-color:var(--app-surface);border-radius:var(--app-radius-pill);opacity:0}
.act.is-busy .act__label{opacity:0}
.act.is-busy .act__spin{opacity:1;animation:bell-spin calc(var(--app-motion-slow) * 2.4) linear infinite}
@keyframes bell-spin{to{transform:rotate(360deg)}}
.row__check{display:grid;place-items:center;width:28px;height:28px;border-radius:var(--app-radius-pill);background:var(--app-ink);color:var(--app-surface);animation:bell-morph var(--app-motion-slow) var(--app-ease-spring) both}
.row__check--rejected{background:var(--app-hover);color:var(--app-ink-2);box-shadow:inset 0 0 0 1px var(--app-line-strong)}
.row__check svg{width:16px;height:16px;fill:none;stroke:currentColor;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
.row__check path{stroke-dasharray:1;stroke-dashoffset:1;animation:bell-draw var(--app-motion-slow) var(--app-ease-out) var(--app-motion-fast) forwards}
@keyframes bell-morph{from{width:48px;border-radius:var(--app-radius-md);transform:scale(.96)}to{width:28px;border-radius:var(--app-radius-pill);transform:none}}
@keyframes bell-draw{to{stroke-dashoffset:0}}
.row__reject{display:grid;grid-template-rows:0fr;transition:grid-template-rows var(--app-motion-base) var(--app-ease-out)}
.row__reject.is-open{grid-template-rows:1fr}
.row__reject-inner{display:flex;align-items:center;gap:var(--app-space-1);min-height:0;overflow:hidden;padding:0 var(--app-space-3) 0 calc(var(--app-space-4) + 32px + var(--app-space-3));opacity:0;transition:opacity var(--app-motion-base) var(--app-ease-out)}
.row__reject.is-open .row__reject-inner{opacity:1}
.row__reject-inner::after{content:"";flex:0 0 100%;order:9;height:var(--app-space-3)}
.row__reject-inner{flex-wrap:wrap}
.row__reject-field{flex:1;min-width:0;margin-right:var(--app-space-1)}
.is-shaking{animation:bell-shake calc(var(--app-motion-slow) * 1.3) var(--app-ease-out) 1}
@keyframes bell-shake{0%,100%{transform:none}18%{transform:translateX(-6px)}36%{transform:translateX(5px)}54%{transform:translateX(-3px)}72%{transform:translateX(2px)}}

.bell-panel__empty{display:flex;align-items:center;justify-content:center;gap:var(--app-space-2);margin:0;padding:var(--app-space-10) var(--app-space-4);color:var(--app-ink-3);font-size:var(--app-text-md)}
.row--skeleton{display:flex;align-items:center;gap:var(--app-space-3);min-height:64px;padding:var(--app-space-3) var(--app-space-4);box-sizing:border-box;animation:none}
.sk-avatar{flex:none;width:32px;height:32px;border-radius:var(--app-radius-pill)}
.sk-lines{flex:1;display:grid;gap:var(--app-space-2)}
.sk-line{display:block;width:72%;height:12px}
.sk-line--short{width:38%}
.bell-panel__foot{border-top:1px solid var(--app-line)}
.bell-panel__center{display:flex;align-items:center;justify-content:center;gap:var(--app-space-1);min-height:44px;color:var(--app-ink);font-size:var(--app-text-md);font-weight:500;text-decoration:none;transition:background-color var(--app-motion-fast) var(--app-ease-out)}
.bell-panel__center .t-icon{transition:transform var(--app-motion-fast) var(--app-ease-out)}
.bell-panel__center:hover{background:var(--app-hover)}
.bell-panel__center:hover .t-icon{transform:translateX(2px)}
.bell-panel__center:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:-2px}
.bell-panel--sheet .act{height:44px;min-width:56px}
.bell-panel--sheet .seg button{height:40px}
.bell-panel--sheet .row__main{min-height:72px}
@media (prefers-reduced-motion:reduce){
  .bell__icon.is-ringing,.row,.row__check,.row__check path,.is-shaking,.row--done .row__main{animation:none}
  .row__check path{stroke-dashoffset:0}
  .bell-pop-enter-active,.bell-pop-leave-active,.bell-mask-enter-active,.bell-mask-leave-active,.seg__thumb.is-ready,.row__reject,.row__reject-inner,.row--leaving,.bell__btn,.act{transition:none}
}
</style>
