<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, useId } from 'vue'
import AppIconButton from '@/components/AppIconButton.vue'

defineProps<{ label: string; options: readonly { content: string; value: string }[] }>()
const emit = defineEmits<{ select: [value: string] }>()
const visible = ref(false)
const anchor = ref<HTMLElement>()
const menu = ref<HTMLElement>()
const menuId = useId()
let focusFrame: number | undefined
let focusGeneration = 0

function menuButtons() {
  return Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('button:not([disabled])') ?? [])
}
function triggerFocus() {
  anchor.value?.querySelector('button')?.focus({ preventScroll: true })
}
function cancelPendingFocus() {
  ++focusGeneration
  if (focusFrame !== undefined) cancelAnimationFrame(focusFrame)
  focusFrame = undefined
}
function openAt(first: boolean) {
  cancelPendingFocus()
  visible.value = true
  const generation = focusGeneration
  let attempts = 0
  const focusMenuItem = () => {
    if (focusGeneration !== generation || !visible.value) return
    const items = menuButtons()
    const item = items[first ? 0 : items.length - 1]
    item?.focus({ preventScroll: true })
    // Popper lazily moves the content into its portal. Focus only after it is visible.
    if ((!item || document.activeElement !== item) && ++attempts < 24) {
      focusFrame = requestAnimationFrame(focusMenuItem)
    }
  }
  void nextTick(focusMenuItem)
}
function close(returnFocus: boolean) {
  cancelPendingFocus()
  visible.value = false
  if (returnFocus) triggerFocus()
}
onBeforeUnmount(cancelPendingFocus)
function popupChanged(next: boolean) {
  if (next) openAt(true)
  else close(false)
}
function onTriggerKey(e: KeyboardEvent) {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    openAt(e.key === 'ArrowDown')
  }
}
function onMenuKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    close(true)
    return
  }
  if (e.key === 'Tab') {
    // Let the native tab order continue forward or backward from the trigger.
    close(true)
    return
  }
  const items = menuButtons()
  if (!items.length) return
  const index = items.indexOf(e.target as HTMLButtonElement)
  const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
  const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1
    : step ? (index < 0 ? (step > 0 ? 0 : items.length - 1) : (items.length + index + step) % items.length) : -1
  if (next < 0) return
  e.preventDefault()
  items[next]?.focus({ preventScroll: true })
}
function choose(value: string) {
  close(true)
  emit('select', value)
}
</script>

<template>
  <t-popup attach="body" trigger="click" placement="bottom-right" overlay-class-name="library-actions-popup" destroy-on-close
    :visible="visible" :overlay-inner-style="{ marginBlock: '4px', padding: '6px', borderRadius: '12px', border: '1px solid var(--kx-line)', boxShadow: 'var(--kx-shadow)' }" @visible-change="popupChanged">
    <span ref="anchor" class="library-actions-menu__trigger" @keydown="onTriggerKey">
      <AppIconButton icon="ellipsis" :label="label" aria-haspopup="menu" :aria-expanded="visible" :aria-controls="visible ? menuId : undefined" />
    </span>
    <template #content>
      <div :id="menuId" ref="menu" class="library-actions-menu" role="menu" :aria-label="label" @keydown="onMenuKey">
        <button v-for="option in options" :key="option.value" type="button" role="menuitem" tabindex="-1"
          @click="choose(option.value)">{{ option.content }}</button>
      </div>
    </template>
  </t-popup>
</template>

<style scoped>
.library-actions-menu__trigger{display:inline-flex;vertical-align:middle}
.library-actions-menu{display:grid;min-width:170px}
.library-actions-menu button{display:block;width:100%;min-height:36px;padding:0 12px;border:0;border-radius:var(--app-radius-sm);background:transparent;text-align:left;color:var(--app-ink);font:inherit;cursor:pointer}
.library-actions-menu button:hover{background:var(--app-hover)}
.library-actions-menu button:focus-visible{background:var(--app-selected);outline:2px solid var(--app-focus-border);outline-offset:-2px}
</style>
