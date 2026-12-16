<script setup lang="ts" generic="T extends string | number">
import { computed, shallowRef, watch, nextTick } from 'vue'

interface TabItem<V> {
  value: V
  label: string
  title?: string
  count?: number | string
  pending?: boolean
  disabled?: boolean
  loading?: boolean
  status?: string
}

const props = defineProps<{
  label: string
  panelId: string
  items: readonly TabItem<T>[]
  value?: string | number
  disabled?: boolean
  automatic?: boolean
}>()
const emit = defineEmits<{ change: [value: T] }>()

// Focus alone must not fetch a document or discard a form. Enter/Space use
// native button clicks. The notification panel can switch immediately.
const rail = shallowRef<HTMLDivElement>()
// Animate the marker, not the button: labels keep their origin on keyboard changes.
watch(() => props.value, async () => {
  const root = rail.value
  if (!root || matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const selected = () => root.querySelector<HTMLElement>('[aria-selected="true"]')
  const previous = selected()?.getBoundingClientRect()
  if (!previous) return
  await nextTick()
  const marker = selected()?.querySelector<HTMLElement>('.app-tabs__marker')
  if (!marker) return
  const target = marker.getBoundingClientRect()
  if (!target.width || Math.abs(previous.bottom - target.bottom) > 1) return
  const motion = { duration: 140, easing: 'cubic-bezier(.2,.75,.2,1)' }
  marker.animate([
    { transform: `translateX(${previous.left - target.left}px) scaleX(${previous.width / target.width})` },
    { transform: 'none' },
  ], motion)
  document.getElementById(props.panelId)?.animate([{ opacity: 0 }, { opacity: 1 }], motion)
})

const focused = shallowRef<T>()
const enabled = computed(() => props.disabled ? [] : props.items.filter(item => !item.disabled))
const tabStop = computed(() => {
  const items = enabled.value
  return items.find(item => item.value === focused.value)?.value
    ?? items.find(item => item.value === props.value)?.value ?? items[0]?.value
})

function activate(item: TabItem<T>) {
  if (!props.disabled && !item.disabled && item.value !== props.value) emit('change', item.value)
}

function navigate(event: KeyboardEvent, value: T) {
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || props.disabled) return
  const tabs = enabled.value
  const index = tabs.findIndex(tab => tab.value === value)
  if (index < 0) return
  const button = event.currentTarget as HTMLButtonElement
  const forward = getComputedStyle(button).direction === 'rtl' ? -1 : 1
  let next: number
  switch (event.key) {
    case 'Home': next = 0; break
    case 'End': next = tabs.length - 1; break
    case 'ArrowRight': next = index + forward; break
    case 'ArrowLeft': next = index - forward; break
    default: return
  }
  event.preventDefault()
  event.stopPropagation()
  const target = tabs[(next + tabs.length) % tabs.length]
  const buttons = button.parentElement?.querySelectorAll<HTMLButtonElement>('[role="tab"]')
  buttons?.[props.items.indexOf(target)]?.focus()
  if (props.automatic) activate(target)
}
</script>

<template>
  <div ref="rail" class="app-tabs" role="tablist" :aria-label="label" @focusout="focused = undefined">
    <button v-for="item in items" :id="panelId + '-tab-' + item.value" :key="item.value"
      class="app-tabs__item" type="button" role="tab" :aria-controls="panelId"
      :aria-selected="item.value === value" :tabindex="item.value === tabStop ? 0 : -1"
      :disabled="disabled || item.disabled" :title="item.title"
      @focus="focused = item.value" @click="activate(item)" @keydown="navigate($event, item.value)">
      <slot name="prefix" :item="item" />
      <span class="app-tabs__label" :data-text="item.label"><span>{{ item.label }}</span></span>
      <span v-if="item.count != null" class="app-tabs__count" :class="{ 'is-pending': item.pending }">{{ item.count }}</span>
      <slot name="suffix" :item="item" />
      <span v-if="item.value === value" aria-hidden="true" class="app-tabs__marker" />
    </button>
  </div>
</template>

<style scoped>
.app-tabs {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  gap: 0 var(--app-space-6);
  min-width: 0;
  box-shadow: inset 0 -1px var(--app-line);
}
.app-tabs__item {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-1);
  position: relative;
  box-sizing: border-box;
  flex: none;
  min-width: 24px;
  min-height: var(--app-space-10);
  margin: 0;
  padding: 0;
  border: none;
  background: none;
  color: var(--app-ink-2);
  font: 500 var(--app-text-base)/22px var(--app-font-family);
  white-space: nowrap;
  cursor: pointer;
}
.app-tabs__item[aria-selected=true], .app-tabs__item:enabled:hover { color: var(--app-ink); }
.app-tabs__item[aria-selected=true] { font-weight: 600; }
.app-tabs__marker {
  transform-origin: left center;
  pointer-events: none;
  position: absolute;
  inset-inline: 0;
  inset-block-end: 0;
  border-block-end: 2px solid currentColor;
}
.app-tabs__item:disabled { cursor: not-allowed; opacity: .6; }
.app-tabs__item:focus-visible {
  outline: 2px solid var(--kx-key);
  outline-offset: 2px;
  border-radius: var(--app-radius-xs);
}
/* Reserve the heavier label's width; changing panels never nudges its neighbour. */
.app-tabs__label { display: grid; }
.app-tabs__label span, .app-tabs__label::before { grid-area: 1 / 1; }
.app-tabs__label::before { content: attr(data-text); font-weight: 600; visibility: hidden; }
.app-tabs__count {
  display: inline-grid;
  place-items: center;
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  font-variant-numeric: tabular-nums;
  font-weight: 500;
  line-height: 18px;
}
.app-tabs__count.is-pending {
  box-sizing: border-box;
  min-width: 18px;
  padding-inline: var(--app-space-1);
  color: var(--app-on-badge);
  background: var(--app-status-pending);
  border-radius: var(--app-radius-pill);
  font-weight: 600;
}
@media (forced-colors: active) {
  .app-tabs__marker { border-color: Highlight; }
}
</style>
