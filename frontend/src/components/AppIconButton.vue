<script setup lang="ts">
import { ref } from 'vue'

defineOptions({ inheritAttrs: false })
withDefaults(defineProps<{
  label: string
  icon: string
  size?: string
  tip?: string
  placement?: 'top' | 'bottom' | 'bottom-right'
}>(), { size: '18px', placement: 'bottom' })

const visible = ref(false)
// A click or Escape can arrive before TDesign's delayed hover event.
let dismissed = false
function dismiss() {
  dismissed = true
  visible.value = false
}
function onFocus(event: FocusEvent) {
  if ((event.currentTarget as HTMLButtonElement).matches(':focus-visible')) visible.value = true
}
</script>

<template>
  <t-tooltip :visible="visible" :content="tip || label" :placement="placement"
    :overlay-inner-style="{ whiteSpace: 'pre-line' }" :delay="150" @visible-change="visible = $event && !dismissed">
    <button type="button" class="app-icon-button" :aria-label="label" v-bind="$attrs"
      @mouseenter="dismissed = false" @focus="onFocus" @blur="dismiss" @keydown.esc="dismiss" @click="dismiss">
      <t-icon :name="icon" :size="size" aria-hidden="true" />
      <slot />
    </button>
  </t-tooltip>
</template>

<style scoped lang="less">
.app-icon-button {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-1);
  box-sizing: border-box;
  min-width: var(--app-icon-button-width, var(--app-icon-button, 26px));
  height: var(--app-icon-button-height, var(--app-icon-button, 26px));
  padding: 0;
  border: 0;
  border-radius: var(--app-radius-md);
  font: inherit;
  color: var(--app-ink-2);
  background: transparent;
  cursor: pointer;
  transition: background-color var(--app-motion-fast), color var(--app-motion-fast), box-shadow var(--app-motion-fast);

  &:where(:hover:enabled) { color: var(--app-ink); background: var(--app-hover); }
  &:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: -2px; }
  &:disabled { opacity: .5; cursor: not-allowed; }
  &.active, &[aria-current] { color: var(--app-ink); background: var(--app-selected); }
  &[aria-pressed="true"] {
    color: var(--app-ink);
    background: var(--app-selected);
  }
  :root[theme-mode="dark"] &[aria-pressed="true"] {
    background: var(--app-selected);
    box-shadow: var(--app-elev-1), 0 0 0 1px var(--app-line-strong);
  }
  &.has-warning {
    color: var(--app-status-danger);
    &::after {
      content: '';
      position: absolute;
      top: 2px;
      right: 2px;
      width: 7px;
      height: 7px;
      border-radius: var(--app-radius-pill);
      background: var(--app-status-danger);
      border: 1.5px solid var(--app-surface);
    }
  }
}
</style>
