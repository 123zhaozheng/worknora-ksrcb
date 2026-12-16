<template>
  <t-popup
    v-model:visible="visible"
    trigger="click"
    placement="bottom-left"
    overlay-class-name="wk-popover"
    :overlay-style="{ padding: 0 }"
    :overlay-inner-style="{ padding: 0 }"
  >
    <template #content>
      <div class="kb-switcher-card">
        <div ref="list" class="kb-switcher-list" @keydown="moveFocus">
          <button
            v-for="item in sortedList"
            :key="item.id"
            type="button"
            class="kb-switcher-row"
            :class="{ active: item.id === currentKbId }"
            :aria-pressed="item.id === currentKbId"
            @click="handleSelect(item.id)"
          >
            <KxzIcon
              :name="iconFor(item.type)"
              class="kb-switcher-row-icon"
              size="16px"
            />
            <span class="kb-switcher-row-name" :title="item.name">{{ item.name }}</span>
            <KxzIcon
              v-if="item.id === currentKbId"
              name="check"
              class="kb-switcher-row-check"
              size="14px"
            />
          </button>
          <div v-if="!sortedList.length" class="kb-switcher-empty">
            {{ t('common.noData') }}
          </div>
        </div>
      </div>
    </template>
    <slot :expanded="visible" />
  </t-popup>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

interface KBEntry {
  id: string
  name: string
  type?: string
}

const props = defineProps<{
  kbList: KBEntry[]
  currentKbId: string
}>()

const emit = defineEmits<{
  (e: 'select', kbId: string): void
}>()

const { t } = useI18n()

const visible = ref(false)
const list = ref<HTMLElement | null>(null)
function rows() {
  return Array.from(list.value?.querySelectorAll<HTMLButtonElement>('button.kb-switcher-row') ?? [])
}
function selectedRow(items: HTMLButtonElement[]) {
  return items.find((item) => item.getAttribute('aria-pressed') === 'true') || items[0]
}
function focusCurrent() {
  if (visible.value) selectedRow(rows())?.focus({ preventScroll: true })
}
function moveFocus(event: KeyboardEvent) {
  if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key) || event.isComposing) return
  const items = rows()
  if (!items.length) return
  const focused = items.indexOf(document.activeElement as HTMLButtonElement)
  const start = focused < 0 ? items.indexOf(selectedRow(items)!) : focused
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1
    : (start + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
  event.preventDefault()
  items[next]?.focus()
}
let trigger: HTMLElement | null = null

function dismiss() {
  visible.value = false
  trigger?.focus({ preventScroll: true })
}

// A teleported popup can mount its content a tick after visible changes.
watch(list, (panel) => { if (panel && trigger?.matches(':focus-visible')) focusCurrent() }, { flush: 'post' })

watch(visible, (open, _, onCleanup) => {
  if (!open) return
  trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
  if (trigger?.matches(':focus-visible')) void nextTick(focusCurrent)
  const onKeydown = (event: KeyboardEvent) => {
    if (event.isComposing) return
    if (event.key === 'Escape') {
      event.stopPropagation()
      dismiss()
      return
    }
    // Keyboard input can arrive while the popup finishes entering and focus
    // still sits on the trigger. Route it to the same existing list.
    if (event.target === trigger) moveFocus(event)
  }
  document.addEventListener('keydown', onKeydown, true)
  onCleanup(() => document.removeEventListener('keydown', onKeydown, true))
})

// Sort the list with the current KB pinned to the top so users always
// see "where they are" without scrolling. The rest preserves the
// caller's order (typically "mine first, then shared"); we don't
// re-sort alphabetically because that loses the recency / share-source
// signal embedded in the input order.
const sortedList = computed<KBEntry[]>(() => {
  const all = props.kbList || []
  const current = all.find((kb) => kb.id === props.currentKbId)
  if (!current) return all
  return [current, ...all.filter((kb) => kb.id !== props.currentKbId)]
})

const iconFor = (type?: string): string => {
  if (type === 'faq') return 'chat-bubble-help'
  return 'folder'
}

const handleSelect = (id: string): void => {
  dismiss()
  if (id === props.currentKbId) return
  emit('select', id)
}
</script>

<style scoped lang="less">
.kb-switcher-card {
  min-width: 220px;
  max-width: min(320px, calc(100vw - var(--app-space-6)));
  /* Mirror the info popover's cap so both header surfaces stay inside
     the viewport on shorter laptops. */
  max-height: min(60vh, 420px);
  display: flex;
  flex-direction: column;
  padding: var(--app-space-1);
  overflow: hidden;
}

.kb-switcher-list {
  flex: 1 1 auto;
  overflow-y: auto;
  overscroll-behavior: contain;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.kb-switcher-row {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-height: var(--app-control-h);
  padding: var(--app-space-1) var(--app-space-2);
  border: none;
  border-radius: var(--app-radius-xs);
  background: transparent;
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-base);
  font-weight: 400;
  line-height: 20px;
  cursor: pointer;
  text-align: start;

  @media (hover:hover) {
    &:hover { background: var(--app-hover); }
  }
  &:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: -2px; }
  &.active {
    background: var(--app-selection-bg);
    color: var(--app-on-selected);
    font-weight: 500;
  }
}

.kb-switcher-row-icon {
  flex: 0 0 auto;
  color: var(--td-text-color-placeholder);

  .kb-switcher-row.active & { color: var(--app-ink); }
}

.kb-switcher-row-name {
  flex: 1 1 auto;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.kb-switcher-row-check {
  flex: 0 0 auto;
  color: var(--app-link);
}

.kb-switcher-empty {
  padding: 16px;
  text-align: center;
  font-size: var(--app-text-sm);
  color: var(--td-text-color-placeholder);
}
</style>
