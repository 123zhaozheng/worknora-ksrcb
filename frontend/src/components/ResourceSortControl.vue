<template>
  <t-popup v-model:visible="panelVisible" trigger="click" placement="bottom-right"
    overlay-class-name="resource-sort-popup" :overlay-inner-style="{ padding: 0 }">
    <template #content>
      <div :id="menuId" ref="menu" class="resource-sort-panel" role="menu"
        :aria-label="t('resourceSort.title')" @keydown="onMenuKey">
        <section v-for="group in groups" :key="group.key" class="resource-sort-group">
          <div class="resource-sort-group__label" :title="group.description">{{ group.label }}</div>
          <div class="resource-sort-group__options">
            <button v-for="option in group.options" :key="option.value" type="button"
              class="resource-sort-option" :class="{ active: modelValue === option.value }"
              role="menuitemradio" :aria-checked="modelValue === option.value" tabindex="-1"
              @click.stop="selectOption(option.value)">
              <span>{{ optionLabel(option) }}</span>
              <t-icon v-if="modelValue === option.value" name="check" size="14px" />
            </button>
          </div>
        </section>
      </div>
    </template>
    <button ref="trigger" type="button" class="resource-sort-trigger" :class="{ active: panelVisible }"
      aria-haspopup="menu" :aria-expanded="panelVisible" :aria-controls="panelVisible ? menuId : undefined"
      @keydown="onTriggerKey"
      :title="`${t('resourceSort.title')}: ${activeLabel}`"
      :aria-label="`${t('resourceSort.title')}: ${activeLabel}`">
      <t-icon name="filter-sort" size="16px" />
      <span class="resource-sort-trigger__label">{{ t('resourceSort.title') }} · {{ activeLabel }}</span>
      <t-icon name="chevron-down" size="14px" class="resource-sort-trigger__caret"
        :class="{ open: panelVisible }" />
    </button>
  </t-popup>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { nextMenuItem } from '@/utils/keyboardMenu'

import {
  RESOURCE_SORT_OPTIONS,
  getResourceSortOption,
  type ResourceSortOption,
  type ResourceSortValue,
} from '@/utils/resourceSorting'

const props = defineProps<{ modelValue: ResourceSortValue }>()
const emit = defineEmits<{ 'update:modelValue': [value: ResourceSortValue] }>()
const { t } = useI18n()
const panelVisible = ref(false)
const menuId = useId()
const menu = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
let openingFocus: 'first' | 'last' | 'current' = 'current'
let focusFrame = 0
let closeHandled = false

const optionLabel = (option: ResourceSortOption) => t(`resourceSort.${option.labelKey}`)

const groups = computed(() => [
  {
    key: 'updated_at',
    label: t('resourceSort.updatedTime'),
    description: t('resourceSort.updatedTimeDescription'),
    options: RESOURCE_SORT_OPTIONS.filter(option => option.sortBy === 'updated_at'),
  },
  {
    key: 'created_at',
    label: t('resourceSort.createdTime'),
    description: t('resourceSort.createdTimeDescription'),
    options: RESOURCE_SORT_OPTIONS.filter(option => option.sortBy === 'created_at'),
  },
  {
    key: 'name',
    label: t('resourceSort.name'),
    description: t('resourceSort.nameDescription'),
    options: RESOURCE_SORT_OPTIONS.filter(option => option.sortBy === 'name'),
  },
])

const activeLabel = computed(() => optionLabel(getResourceSortOption(props.modelValue)))

function selectOption(value: ResourceSortValue) {
  if (!panelVisible.value) return
  if (value !== props.modelValue) emit('update:modelValue', value)
  closeAndFocusTrigger()
}

function itemButtons() {
  return Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('button[role=menuitemradio]') ?? [])
}
function focusOpen(attempts = 12) {
  cancelAnimationFrame(focusFrame)
  if (!panelVisible.value || attempts < 1) return
  focusFrame = requestAnimationFrame(() => {
    if (!panelVisible.value || menu.value?.contains(document.activeElement)) return
    const rows = itemButtons()
    const first = openingFocus === 'last' ? rows.at(-1) : openingFocus === 'first' ? rows[0]
      : rows.find(el => el.getAttribute('aria-checked') === 'true') ?? rows[0]
    first?.focus({ preventScroll: true })
    if (!menu.value?.contains(document.activeElement)) focusOpen(attempts - 1)
  })
}
function closeAndFocusTrigger() {
  closeHandled = true
  panelVisible.value = false
  trigger.value?.focus({ preventScroll: true })
}
function closeByKeyboard(event: KeyboardEvent) {
  if (!panelVisible.value || !['Escape', 'Tab'].includes(event.key)) return false
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
  }
  // Focus the trigger before native Tab traversal; restart from its spot
  // rather than the popup's teleported DOM location.
  closeAndFocusTrigger()
  return true
}
function onTriggerKey(event: KeyboardEvent) {
  if (closeByKeyboard(event)) return
  if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
  event.preventDefault()
  event.stopPropagation()
  openingFocus = event.key === 'ArrowDown' ? 'first' : 'last'
  if (panelVisible.value) focusOpen()
  else panelVisible.value = true
}
function onMenuKey(event: KeyboardEvent) {
  if (closeByKeyboard(event)) return
  const items = itemButtons()
  const index = nextMenuItem(event.key, items.indexOf(document.activeElement as HTMLButtonElement), items.length)
  if (index === null) return
  event.preventDefault()
  event.stopPropagation()
  items[index]?.focus()
}
watch([panelVisible, menu], ([open], [wasOpen]) => {
  if (open) {
    closeHandled = false
    focusOpen()
  } else {
    cancelAnimationFrame(focusFrame)
    openingFocus = 'current'
    if (wasOpen && !closeHandled) void nextTick(() => {
      if (!panelVisible.value && document.activeElement === document.body) {
        trigger.value?.focus({ preventScroll: true })
      }
    })
  }
}, { flush: 'post' })
onBeforeUnmount(() => cancelAnimationFrame(focusFrame))
</script>

<style scoped lang="less">
.resource-sort-trigger {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  max-width: 180px;
  height: 32px;
  padding: 0 10px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-sm);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-md);
  cursor: pointer;
  transition: color 0.12s ease, background-color 0.12s ease, border-color 0.12s ease;

  &:hover,
  &.active {
    color: var(--td-text-color-primary);
    background: var(--td-bg-color-container-hover);
  }

  &__label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__caret {
    flex-shrink: 0;
    transition: transform 0.15s ease;

    &.open {
      transform: rotate(180deg);
    }
  }
}

.resource-sort-panel {
  width: 260px;
  max-width: calc(100vw - 32px);
  padding: 4px;
  box-sizing: border-box;
  max-height: min(18rem, calc(100dvh - 56px));
  overflow-y: auto;
  color: var(--td-text-color-primary);
}

.resource-sort-group {
  & + & {
    margin-top: 4px;
    padding-top: 4px;
    border-top: 1px solid var(--td-component-stroke);
  }

  &__label {
    padding: 6px 8px 2px;
    color: var(--td-text-color-placeholder);
    font-size: var(--app-text-xs);
    line-height: 18px;
  }

  &__options {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 2px;
  }
}

.resource-sort-option {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  min-width: 0;
  height: 32px;
  padding: 0 8px;
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--td-text-color-primary);
  font-family: var(--app-font-family);
  font-size: var(--app-text-md);
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &.active {
    color: var(--td-brand-color);
    font-weight: 500;
  }
}

.resource-sort-trigger:focus-visible,
.resource-sort-option:focus-visible {
  outline: 2px solid var(--td-brand-color);
  outline-offset: -2px;
}

@media (max-width: 720px) {
  .resource-sort-trigger,
  .resource-sort-option { min-height: 44px; }
}

@media (prefers-reduced-motion: reduce) {
  .resource-sort-trigger,
  .resource-sort-trigger__caret { transition: none; }
}
</style>
