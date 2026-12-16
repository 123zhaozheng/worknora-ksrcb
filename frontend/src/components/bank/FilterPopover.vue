<script setup lang="ts">
// One funnel button that holds every filter (and sort) of a list page.
// The popover edits a draft; 应用 commits it, 重置 returns the draft to the
// defaults, Esc / outside click discards it. ≤480px it becomes a bottom sheet.
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

export type FilterValue = string | string[]
export type FilterOption = { value: string; label: string; count?: number; disabled?: boolean }
export type FilterGroup = {
  key: string
  label: string
  /** single: pills, one at a time (tap again to clear unless `required`); multi: pills, any number; select: dropdown. */
  type?: 'single' | 'multi' | 'select'
  options: FilterOption[]
  note?: string
  placeholder?: string
  /** Always has a value (e.g. sort): its pill cannot be cleared. */
  required?: boolean
  /** Does not narrow the list (e.g. sort): not counted for the dot. */
  neutral?: boolean
}
export type FilterModel = Record<string, FilterValue | undefined>

const props = withDefaults(defineProps<{
  groups: FilterGroup[]
  variant?: 'library' | 'directory' | 'plaza'
  modelValue: FilterModel
  /** Value of each group when nothing is filtered; missing keys mean '' / []. */
  defaults?: FilterModel
  label?: string
  disabled?: boolean
}>(), { defaults: () => ({}), label: '', disabled: false })
const emit = defineEmits<{ (e: 'update:modelValue', v: FilterModel): void; (e: 'apply', v: FilterModel): void }>()
const { t } = useI18n()

const uid = `fp-${Math.random().toString(36).slice(2, 8)}`
const isMulti = (g: FilterGroup) => g.type === 'multi'
const base = (g: FilterGroup): FilterValue => props.defaults[g.key] ?? (isMulti(g) ? [] : '')
const norm = (g: FilterGroup, v: FilterValue | undefined): FilterValue => v ?? base(g)
const same = (a: FilterValue, b: FilterValue) => Array.isArray(a) || Array.isArray(b)
  ? [...(a as string[] || [])].sort().join('\u0001') === [...(b as string[] || [])].sort().join('\u0001')
  : a === b
const clone = (m: FilterModel): FilterModel => Object.fromEntries(props.groups.map(g => {
  const v = norm(g, m[g.key]); return [g.key, Array.isArray(v) ? [...v] : v]
}))

// Options known to match nothing are hidden (unless picked), and so is a group
// left with a single choice: a filter that cannot narrow anything is noise.
const shown = computed(() => props.groups.map(g => {
  const cur = norm(g, props.modelValue[g.key])
  const keep = (o: FilterOption) => o.count !== 0 || o.value === '' || (Array.isArray(cur) ? cur.includes(o.value) : cur === o.value)
  return { ...g, options: g.options.filter(keep) }
}).filter(g => g.options.length > 1 || !same(norm(g, props.modelValue[g.key]), base(g))))
const activeCount = computed(() => props.groups.filter(g => !g.neutral && !same(norm(g, props.modelValue[g.key]), base(g))).length)
const triggerLabel = computed(() => {
  const name = props.label || t('bankShare.filter.label')
  return activeCount.value ? t('bankShare.filter.active', { name, count: activeCount.value }) : name
})

const open = ref(false)
const draft = ref<FilterModel>({})
const trigger = ref<HTMLButtonElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const pos = ref({ top: 0, left: 0, max: 480 })
const width = computed(() => props.variant === 'library' ? 294 : props.variant === 'directory' ? 320 : props.variant === 'plaza' ? 304 : 280)

function place() {
  const el = trigger.value
  if (!el) return
  const r = el.getBoundingClientRect()
  const left = Math.min(Math.max(8, r.right - width.value), window.innerWidth - width.value - 8)
  const top = r.bottom + (props.variant === 'library' ? 4 : 8)
  pos.value = { top, left, max: Math.max(220, window.innerHeight - top - 12) }
}
function show() {
  if (props.disabled) return
  draft.value = clone(props.modelValue)
  place(); open.value = true
  void nextTick(() => {
    const first = panel.value?.querySelector<HTMLElement>('[aria-pressed="true"], button, [tabindex="0"], input')
    first?.focus({ preventScroll: true })
  })
}
function close(restoreFocus = true) {
  if (!open.value) return
  open.value = false
  if (restoreFocus) void nextTick(() => trigger.value?.focus({ preventScroll: true }))
}
const toggle = () => (open.value ? close() : show())

function picked(g: FilterGroup, v: string) {
  const cur = norm(g, draft.value[g.key])
  return Array.isArray(cur) ? cur.includes(v) : cur === v
}
function pick(g: FilterGroup, v: string) {
  const cur = norm(g, draft.value[g.key])
  if (isMulti(g)) {
    const list = [...(cur as string[])]
    const i = list.indexOf(v)
    if (i >= 0) list.splice(i, 1); else list.push(v)
    draft.value = { ...draft.value, [g.key]: list }
  } else {
    const next = cur === v && !g.required ? base(g) : v
    draft.value = { ...draft.value, [g.key]: next }
  }
}
function setSelect(g: FilterGroup, v: unknown) { draft.value = { ...draft.value, [g.key]: v == null ? base(g) : String(v) } }
const draftDirty = computed(() => props.groups.some(g => !same(norm(g, draft.value[g.key]), base(g))))
function reset() { draft.value = clone(props.defaults) }
function apply() {
  const v = clone(draft.value)
  emit('update:modelValue', v); emit('apply', v)
  close()
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') { e.stopPropagation(); close(); return }
  if (e.key !== 'Tab' || !panel.value) return
  const items = [...panel.value.querySelectorAll<HTMLElement>('button:not([disabled]), input:not([disabled]), [tabindex="0"]')]
    .filter(el => el.getClientRects().length)
  if (!items.length) return
  const first = items[0], last = items[items.length - 1]
  if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus() }
  else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus() }
}
function onOutside(e: PointerEvent) {
  const el = e.target as Element | null
  if (!el || panel.value?.contains(el) || trigger.value?.contains(el) || el.closest?.('.t-popup, .fp-select-popup')) return
  close(false)
}
function onViewport() { if (open.value) place() }
watch(open, on => {
  if (on) {
    document.addEventListener('pointerdown', onOutside, true)
    window.addEventListener('resize', onViewport)
    window.addEventListener('scroll', onViewport, true)
  } else {
    document.removeEventListener('pointerdown', onOutside, true)
    window.removeEventListener('resize', onViewport)
    window.removeEventListener('scroll', onViewport, true)
  }
})
onBeforeUnmount(() => { open.value = false; document.removeEventListener('pointerdown', onOutside, true); window.removeEventListener('resize', onViewport); window.removeEventListener('scroll', onViewport, true) })
const selectAttach = () => panel.value || document.body
defineExpose({ show, close, activeCount })
</script>

<template>
  <span class="fp" :data-variant="variant">
    <button ref="trigger" type="button" class="fp-trigger" :class="{ 'is-open': open, 'is-active': activeCount > 0 }"
      :disabled="disabled" aria-haspopup="dialog" :aria-expanded="open" :aria-controls="open ? uid : undefined"
      :aria-label="triggerLabel" :title="triggerLabel" @click="toggle">
      <KxzIcon name="filter" size="16px" />
      <span v-if="variant === 'directory'">{{ t('bankShare.filter.label') }}</span>
      <span v-if="activeCount > 0" class="fp-dot" aria-hidden="true" />
    </button>
    <Teleport to="body">
      <Transition name="fp-backdrop"><div v-if="open" class="fp-backdrop" aria-hidden="true" @click="close()" /></Transition>
      <Transition name="fp-pop">
        <div v-if="open" :id="uid" ref="panel" class="fp-panel" :data-variant="variant" role="dialog" :aria-label="label || t('bankShare.filter.label')"
          :style="{ '--fp-width': width + 'px', '--fp-top': pos.top + 'px', '--fp-left': pos.left + 'px', '--fp-max': pos.max + 'px' }" @keydown="onKey">
          <span class="fp-grab" aria-hidden="true" />
          <div class="fp-body">
            <section v-for="g in shown" :key="g.key" class="fp-group" :aria-labelledby="`${uid}-${g.key}`">
              <span v-if="g.note" class="fp-note">{{ g.note }}</span>
              <h3 :id="`${uid}-${g.key}`" class="fp-group__label">{{ g.label }}</h3>
              <t-select v-if="g.type === 'select'" class="fp-select" size="medium" :model-value="(draft[g.key] as string) || undefined"
                :options="g.options.map(o => ({ value: o.value, label: o.count == null ? o.label : `${o.label}（${o.count}）`, disabled: o.disabled }))"
                :placeholder="g.placeholder" :clearable="!g.required" :aria-label="g.label"
                :popup-props="{ attach: selectAttach, overlayClassName: 'fp-select-popup' }"
                @change="(v: unknown) => setSelect(g, v)" />
              <div v-else class="fp-pills" :data-choice="g.type" role="group" :aria-labelledby="`${uid}-${g.key}`">
                <button v-for="o in g.options" :key="o.value" type="button" class="fp-pill" :class="{ 'is-on': picked(g, o.value) }"
                  :aria-pressed="picked(g, o.value)" :disabled="o.disabled" @click="pick(g, o.value)">
                  <span>{{ o.label }}</span><span v-if="o.count != null" class="fp-pill__count">{{ o.count }}</span>
                </button>
              </div>
            </section>
          </div>
          <footer class="fp-foot">
            <button type="button" class="fp-reset" :disabled="!draftDirty" @click="reset">{{ t('bankShare.filter.reset') }}</button>
            <t-button theme="primary" size="small" class="fp-apply" @click="apply">{{ t('bankShare.filter.apply') }}</t-button>
          </footer>
        </div>
      </Transition>
    </Teleport>
  </span>
</template>

<style scoped>
.fp{position:relative;display:inline-flex;flex:none}
.fp-trigger{position:relative;display:grid;place-items:center;width:var(--app-control-h);height:var(--app-control-h);padding:0;border:1px solid var(--app-line);border-radius:var(--app-radius-pill);background:var(--app-surface);color:var(--app-ink-2);cursor:pointer;box-sizing:border-box;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out),border-color var(--app-motion-fast) var(--app-ease-out)}
.fp-trigger:hover{background:var(--app-hover);color:var(--app-ink)}
.fp-trigger.is-open{background:var(--app-selected);color:var(--app-ink);border-color:var(--app-line-strong)}
.fp-trigger.is-active{color:var(--app-ink)}
.fp-trigger:disabled{cursor:not-allowed;opacity:.5}
.fp-trigger:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.fp-dot{position:absolute;top:5px;right:5px;width:7px;height:7px;border-radius:var(--app-radius-pill);background:var(--app-ink);box-shadow:0 0 0 2px var(--app-surface);animation:fp-dot-in var(--app-motion-base) var(--app-ease-spring)}
@keyframes fp-dot-in{from{transform:scale(0)}to{transform:scale(1)}}

.fp-backdrop{display:none}
.fp-panel{position:fixed;top:var(--fp-top);left:var(--fp-left);z-index:var(--z-popover);width:var(--fp-width);max-height:var(--fp-max);display:flex;flex-direction:column;box-sizing:border-box;background:var(--app-surface);color:var(--app-ink);border:1px solid var(--app-line);border-radius:var(--app-radius-xl);box-shadow:var(--app-shadow-pop);transform-origin:top right}
.fp-grab{display:none}
.fp-body{display:grid;gap:var(--app-space-4);padding:var(--app-space-4) var(--app-space-4) var(--app-space-3);overflow:auto;min-height:0}
.fp-group{display:grid;gap:var(--app-space-2);min-width:0}
.fp-group__label{margin:0;color:var(--app-ink-2);font-size:var(--app-text-sm);font-weight:500;line-height:1.4}
.fp-pills{display:flex;flex-wrap:wrap;gap:6px}
.fp-pill{display:inline-flex;align-items:center;gap:4px;min-height:28px;padding:0 var(--app-space-3);border:1px solid var(--app-line);border-radius:var(--app-radius-pill);background:var(--app-surface);color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);line-height:1;cursor:pointer;white-space:nowrap;box-sizing:border-box;transition:background-color var(--app-motion-fast) var(--app-ease-out),color var(--app-motion-fast) var(--app-ease-out),border-color var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-fast) var(--app-ease-spring)}
.fp-pill:hover:not(:disabled){background:var(--app-hover);color:var(--app-ink)}
.fp-pill:active:not(:disabled){transform:scale(.96)}
.fp-pill.is-on{background:var(--app-ink);border-color:var(--app-ink);color:var(--app-surface)}
.fp-pill:disabled{opacity:.45;cursor:not-allowed}
.fp-pill__count{font-variant-numeric:tabular-nums;opacity:.6}
.fp-pill:focus-visible,.fp-reset:focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.fp-select{width:100%}
.fp-foot{display:flex;align-items:center;justify-content:space-between;gap:var(--app-space-2);padding:var(--app-space-2) var(--app-space-4) var(--app-space-3);border-top:1px solid var(--app-line)}
.fp-reset{padding:4px 0;border:0;background:none;color:var(--app-ink-2);font:inherit;font-size:var(--app-text-sm);cursor:pointer}
.fp-reset:hover:not(:disabled){color:var(--app-ink)}
.fp-reset:disabled{color:var(--app-ink-3);cursor:default}

.fp-pop-enter-active{transition:opacity var(--app-motion-fast) var(--app-ease-out),transform var(--app-motion-base) var(--app-ease-spring)}
.fp-pop-leave-active{transition:opacity var(--app-motion-instant) var(--app-ease-out),transform var(--app-motion-instant) var(--app-ease-out)}
.fp-pop-enter-from,.fp-pop-leave-to{opacity:0;transform:translateY(-4px) scale(.97)}

[data-variant] .fp-trigger{border-color:var(--kx-edge);border-radius:var(--app-radius-lg);width:36px;height:36px}
[data-variant="directory"] .fp-trigger{display:inline-flex;align-items:center;gap:6px;width:auto;padding-inline:12px;font:500 var(--app-text-base)/22px var(--kx-font)}
.fp-panel[data-variant]{border-radius:var(--app-radius-xl);box-shadow:var(--kx-shadow)}
.fp-panel[data-variant] .fp-group__label{font:500 var(--app-text-sm)/20px var(--kx-font)}
.fp-panel[data-variant] .fp-pill{gap:8px;min-height:32px;padding:0 8px;border:0;border-radius:var(--app-radius-sm);font:500 var(--app-text-sm)/20px var(--kx-font)}
.fp-panel[data-variant] .fp-pill.is-on{color:var(--kx-jade);background:var(--kx-on)}
.fp-note{border-top:1px solid var(--kx-line);padding-top:12px;color:var(--kx-note);font:400 var(--app-text-sm)/20px var(--kx-font)}
.fp-panel[data-variant="directory"] .fp-group__label{font:550 var(--app-text-base)/22px var(--kx-font)}
.fp-panel[data-variant="directory"] .fp-pills{gap:4px}
.fp-panel[data-variant="library"] .fp-body{padding:6px;gap:12px}
.fp-panel[data-variant="library"] .fp-group{gap:4px}
.fp-panel[data-variant="library"] .fp-group__label{padding:4px 8px 0}
.fp-panel[data-variant="library"] .fp-pills{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 4px}
.fp-panel[data-variant="library"] .fp-pill::before{content:'';flex:none;box-sizing:border-box;width:16px;height:16px;border:1px solid var(--kx-edge);border-radius:var(--app-radius-xs);background:var(--kx-paper)}
.fp-panel[data-variant="library"] .fp-pill.is-on::before{border:4px solid var(--kx-jade);background:var(--kx-jade);box-shadow:inset 0 0 0 2px var(--kx-paper)}
.fp-panel[data-variant="library"] [data-choice="single"] .fp-pill::before{border-radius:50%}
.fp-panel[data-variant="library"] [data-choice="single"] .fp-pill.is-on::before{border-width:5px;background:var(--kx-paper)}
.fp-panel[data-variant="library"] .fp-pill__count{margin-left:auto}
@media(min-width:481px){
  .fp-panel[data-variant="directory"] .fp-apply,.fp-panel[data-variant="directory"] .fp-reset{min-height:32px}
  .fp-panel[data-variant="plaza"]{max-height:min(var(--fp-max),460px,calc(100vh - 176px))}
  .fp-panel[data-variant="plaza"] .fp-group__label{font-weight:600}
  .fp-panel[data-variant="plaza"] .fp-body{padding:16px;gap:16px}
  .fp-panel[data-variant].fp-pop-enter-active{transition:opacity var(--app-motion-base) var(--kx-ease),transform var(--app-motion-base) var(--kx-ease)}
  .fp-panel[data-variant].fp-pop-leave-active{transition:opacity var(--app-motion-instant) var(--kx-ease),transform var(--app-motion-instant) var(--kx-ease)}
  .fp-panel[data-variant].fp-pop-enter-from,.fp-panel[data-variant].fp-pop-leave-to{transform:translateY(-4px)}
  .fp-panel[data-variant="plaza"].fp-pop-enter-from{transform:translateY(6px)}
}
@media(pointer:coarse){
  [data-variant] .fp-trigger{min-width:44px;min-height:44px}
  .fp-panel[data-variant] .fp-pill{min-height:44px}
}
@media (max-width:480px){
  .fp-backdrop{display:block;position:fixed;inset:0;z-index:var(--z-popover);background:rgba(var(--app-ink-rgb), 0.28)}
  .fp-backdrop-enter-active,.fp-backdrop-leave-active{transition:opacity var(--app-motion-base) var(--app-ease-out)}
  .fp-backdrop-enter-from,.fp-backdrop-leave-to{opacity:0}
  .fp-panel{top:auto;left:0;right:0;bottom:0;width:auto;max-height:min(82dvh,640px);border-radius:var(--app-radius-xl) var(--app-radius-xl) 0 0;border-bottom:0;transform-origin:bottom center;padding-bottom:env(safe-area-inset-bottom)}
  .fp-grab{display:block;width:36px;height:4px;margin:var(--app-space-2) auto 0;border-radius:var(--app-radius-pill);background:var(--app-line-strong)}
  .fp-body{gap:var(--app-space-5);padding:var(--app-space-3) var(--app-space-5) var(--app-space-4)}
  .fp-pills{gap:var(--app-space-2)}
  .fp-pill{min-height:40px;padding:0 var(--app-space-4);font-size:var(--app-text-md)}
  .fp-foot{padding:var(--app-space-3) var(--app-space-5)}
  .fp-reset{min-height:44px;padding:0 var(--app-space-2)}
  .fp-apply{height:44px;min-width:120px}
  .fp-pop-enter-active{transition:transform var(--app-motion-slow) var(--app-ease-out),opacity var(--app-motion-fast) var(--app-ease-out)}
  .fp-pop-leave-active{transition:transform var(--app-motion-base) var(--app-ease-in-out),opacity var(--app-motion-base) var(--app-ease-out)}
  .fp-pop-enter-from,.fp-pop-leave-to{opacity:1;transform:translateY(100%)}
}
@media (prefers-reduced-motion:reduce){
  .fp-pop-enter-active,.fp-pop-leave-active,.fp-backdrop-enter-active,.fp-backdrop-leave-active{transition:opacity var(--app-motion-instant) linear}
  .fp-pop-enter-from,.fp-pop-leave-to{transform:none}
  .fp-dot{animation:none}
}
</style>
