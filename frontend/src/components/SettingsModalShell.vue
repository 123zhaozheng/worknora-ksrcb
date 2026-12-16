<template>
  <Teleport to="body">
    <Transition name="settings-modal-shell">
      <div v-if="visible" class="settings-modal-shell settings-overlay" :class="overlayClass" :style="{ zIndex }"
        @click.self="emit('close')">
        <div ref="dialog" class="settings-modal" role="dialog" aria-modal="true" :aria-label="title"
          :tabindex="manageFocus ? -1 : undefined" @keydown.tab="containTab">
          <div v-if="loading" class="editor-initializing" role="status" :aria-label="$t('common.loading')">
            <t-loading size="medium" :text="$t('common.loading')" />
          </div>

          <button class="close-btn" type="button" @click="emit('close')" :aria-label="$t('common.close')">
            <KxzIcon name="close" size="20px" />
          </button>

          <div class="settings-container">
            <aside class="settings-sidebar">
              <div class="sidebar-header">
                <h2 class="sidebar-title">{{ title }}</h2>
                <slot name="sidebar-header-extra" />
              </div>
              <nav ref="nav" class="settings-nav" :aria-label="title" :data-guide="navGuide || undefined">
                <slot name="nav">
                  <template v-for="group in navGroups" :key="group.key">
                    <div class="nav-group-title">{{ group.label }}</div>
                    <button type="button" v-for="item in group.items" :aria-current="modelValue === item.key ? 'page' : undefined" :key="item.key" :class="['nav-item', { active: modelValue === item.key }]"
                      :data-guide="navItemGuidePrefix ? `${navItemGuidePrefix}-${item.key}` : undefined"
                      @click="emit('update:modelValue', item.key)">
                      <slot name="nav-icon" :item="item" :active="modelValue === item.key">
                        <KxzIcon :name="item.icon" class="nav-icon" />
                      </slot>
                      <span class="nav-label">{{ item.label }}</span>
                      <span v-if="showBadge(item)" :class="['nav-badge', item.badgeClass]">{{ item.badge }}</span>
                    </button>
                  </template>
                </slot>
              </nav>
            </aside>

            <div class="settings-content">
              <div ref="body" class="settings-body">
                <slot />
              </div>
              <div v-if="$slots.footer || $slots['footer-note']" class="settings-footer">
                <slot name="footer-note" />
                <div class="settings-footer-actions">
                  <slot name="footer" />
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { trapDialogTab } from '@/composables/useCompactViewport'

/**
 * 全屏"设置类"弹窗壳：遮罩 + 1080×780 面板 + 左侧分组导航 + 右侧内容 + 可选底栏。
 * 被 Settings / AgentEditorModal / OrganizationSettingsModal / KnowledgeBaseEditorModal 共用，
 * 关闭行为（Esc / 遮罩 / 未保存守卫）由消费方通过 useModalShell 决定，本组件只发出 `close`。
 *
 * 样式为非 scoped、以 `.settings-modal-shell` 为根前缀，这样通过 `nav` 插槽自定义导航的消费方
 * 也能复用 .nav-item / .nav-icon 等基础样式。
 */
export interface SettingsModalNavItem {
  key: string
  label: string
  icon?: string
  badge?: number | string | null
  /** 额外的徽标 class，例如 'nav-badge-count' */
  badgeClass?: string
  /** 徽标为 0 时是否仍显示 */
  showZeroBadge?: boolean
  [extra: string]: unknown
}

export interface SettingsModalNavGroup {
  key: string
  label: string
  items: SettingsModalNavItem[]
}

const props = withDefaults(
  defineProps<{
    visible: boolean
    title: string
    /** 当前分区 key（v-model） */
    modelValue?: string
    navGroups?: SettingsModalNavGroup[]
    loading?: boolean
    zIndex?: number
    overlayClass?: string
    navGuide?: string
    navItemGuidePrefix?: string
    manageFocus?: boolean
    /** Stable trigger when the original opener was a transient menu item. */
    focusReturnFallback?: string
  }>(),
  {
    modelValue: '',
    navGroups: () => [],
    loading: false,
    zIndex: 1100,
    overlayClass: '',
    navGuide: '',
    navItemGuidePrefix: '',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', key: string): void
  (e: 'close'): void
}>()

const nav = ref<HTMLElement>()
const dialog = ref<HTMLElement>()
const body = ref<HTMLElement>()
let opener: HTMLElement | null = null
let focusSession = 0
let shouldRestore = false

function isFocusTarget(element: HTMLElement | null): element is HTMLElement {
  return !!element?.isConnected && element.tabIndex >= 0 && element.getClientRects().length > 0 &&
    !element.matches(':disabled') && !element.closest('[hidden],[inert],[aria-hidden="true"],[aria-disabled="true"]') &&
    getComputedStyle(element).visibility === 'visible'
}

function returnFocus() {
  if (!shouldRestore) return
  shouldRestore = false
  const previous = opener
  const session = focusSession
  opener = null
  function restore() {
    if (session !== focusSession) return
    const fallback = props.focusReturnFallback
    const options = [previous, ...(fallback ? document.querySelectorAll<HTMLElement>(fallback) : [])]
    options.some(element => {
      if (!isFocusTarget(element) || element.closest('.t-drawer:not(.t-drawer--open)')) return false
      element.focus({ preventScroll: true })
      return document.activeElement === element
    })
  }
  // On deep links there is no opener. A newly mounted but closed TDesign
  // drawer can claim focus after the route changes. Repair only lost focus:
  // never interrupt an actual user action or an open nested dialog.
  void nextTick(() => {
    restore()
    requestAnimationFrame(() => {
      const active = document.activeElement
      if (!active || active === document.body || active.closest('.t-drawer:not(.t-drawer--open)')) restore()
    })
  })
}
watch(() => props.visible, async visible => {
  if (!props.manageFocus) return
  if (!visible) { returnFocus(); return }
  const session = ++focusSession
  shouldRestore = true
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  if (session === focusSession && props.visible) dialog.value?.focus({ preventScroll: true })
}, { immediate: true })
onBeforeUnmount(returnFocus)
const nestedSurface = '.t-dialog, .t-drawer--open, .t-drawer__content-wrapper'
function visiblePortal() {
  const windows = document.querySelectorAll<HTMLElement>('.t-dialog, .t-drawer--open .t-drawer__content-wrapper')
  return Array.from(windows).reverse().find(el => el.getClientRects().length &&
    !el.closest('[inert],[aria-hidden="true"]') && getComputedStyle(el).visibility === 'visible')
}
function containTab(event: KeyboardEvent) {
  if (!props.manageFocus || !dialog.value) return
  const child = event.target instanceof Element ? event.target.closest<HTMLElement>(nestedSurface) : null
  const root = child ?? visiblePortal() ?? dialog.value
  trapDialogTab(event, root, root)
}

// TDesign mounts nested dialogs and drawers on <body>. Their Tab events
// cannot bubble through the parent dialog's @keydown handler. Reuse the
// same focus loop for just the visible form, never the page behind it.
function containPortalTab(event: KeyboardEvent) {
  const root = dialog.value
  if (event.key !== 'Tab' || event.defaultPrevented || !root || !(event.target instanceof Element)) return
  if (root.contains(event.target)) return
  const child = event.target.closest<HTMLElement>(nestedSurface)
  if (child?.getClientRects().length) {
    trapDialogTab(event, child, child)
  } else if (event.target === document.body) {
    // A field may have been removed following an async save. Do not let
    // the first Tab then jump to a link behind the overlay.
    const active = visiblePortal()
    trapDialogTab(event, active ?? root, active ?? root)
  }
}

watch(() => props.manageFocus && props.visible, (active, _, cleanup) => {
  if (!active || typeof document === 'undefined') return
  document.addEventListener('keydown', containPortalTab)
  cleanup(() => document.removeEventListener('keydown', containPortalTab))
}, { immediate: true })
function revealSection() {
  const strip = nav.value
  const current = strip?.querySelector<HTMLElement>('[aria-current="page"]')
  if (!strip || !current) return
  const item = current.getBoundingClientRect()
  const bounds = strip.getBoundingClientRect()
  if (item.left < bounds.left || item.right > bounds.right) {
    strip.scrollLeft += item.left - bounds.left - (bounds.width - item.width) / 2
  }
  if (item.top < bounds.top || item.bottom > bounds.bottom) {
    strip.scrollTop += item.top - bounds.top - (bounds.height - item.height) / 2
  }
}
watch(nav, (element, _, onCleanup) => {
  if (!element || typeof ResizeObserver === 'undefined') return
  const observer = new ResizeObserver(revealSection)
  observer.observe(element)
  onCleanup(() => observer.disconnect())
}, { flush: 'post' })
watch(() => props.modelValue, () => {
  revealSection()
  if (props.manageFocus && body.value) body.value.scrollTop = 0
}, { flush: 'post' })

function showBadge(item: SettingsModalNavItem): boolean {
  if (item.badge == null || item.badge === '') return false
  if (typeof item.badge === 'number' && item.badge <= 0) return !!item.showZeroBadge
  return true
}
</script>

<style lang="less">
.settings-modal-shell.settings-overlay {
  position: fixed;
  // Stops at a docked assistant panel.
  inset: 0 var(--assistant-dock-width, 0px) 0 0;
  background: rgba(28, 27, 26, .32);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--app-space-5);
  overscroll-behavior: none;
}

.settings-modal-shell {
  .settings-modal {
    position: relative;
    width: 100%;
    // 1080×780：给成员表 / 系统设置这类多列内容留足机构；外层 20px padding 后 1120，
    // 1280+ 的笔记本都放得下；更窄的视口由 width: 100% 收缩。
    max-width: 1080px;
    height: 780px;
    max-height: calc(100vh - 40px);
    background: var(--app-surface);
    border: 1px solid var(--app-line);
    border-radius: var(--app-radius-xl);
    box-shadow: var(--app-shadow-pop);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .editor-initializing {
    position: absolute;
    inset: 0;
    z-index: 20;
    display: flex;
    align-items: center;
    justify-content: center;
    background: var(--td-bg-color-container);
  }

  .close-btn {
    position: absolute;
    top: var(--app-space-4);
    right: var(--app-space-4);
    width: 32px;
    height: 32px;
    border: none;
    background: transparent;
    border-radius: var(--app-radius-sm);
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--app-ink-3);
    transition: background var(--app-motion-fast) ease, color var(--app-motion-fast) ease;
    z-index: 10;

    &:hover {
      background: var(--app-hover);
      color: var(--app-ink);
    }

    &:focus-visible {
      outline: 2px solid var(--td-brand-color);
      outline-offset: 2px;
    }
  }

  .settings-container {
    display: flex;
    height: 100%;
    width: 100%;
    overflow: hidden;
  }

  .settings-sidebar {
    width: 200px;
    background-color: var(--app-sidebar);
    border-right: 1px solid var(--app-line);
    flex-shrink: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .sidebar-header {
    display: flex;
    align-items: center;
    min-height: 56px;
    box-sizing: border-box;
    padding: var(--app-space-3) var(--app-space-5) var(--app-space-2);
    flex-shrink: 0;
  }

  .sidebar-title {
    margin: 0;
    font-size: var(--app-text-lg);
    font-weight: 600;
    color: var(--app-ink);
  }

  .settings-nav {
    flex: 1;
    padding: 0 var(--app-space-3) var(--app-space-3);
    overflow-y: auto;
    min-height: 0;

    &::-webkit-scrollbar {
      width: 6px;
    }

    &::-webkit-scrollbar-track {
      background: var(--td-bg-color-secondarycontainer);
    }

    &::-webkit-scrollbar-thumb {
      background: var(--td-gray-color-5);
      border-radius: var(--app-radius-xs);
    }

    &::-webkit-scrollbar-thumb:hover {
      background: var(--td-gray-color-6);
    }
  }

  .nav-group-title {
    padding: var(--app-space-4) var(--app-space-3) var(--app-space-1);
    color: var(--app-ink-3);
    font-size: var(--app-text-sm);
    font-weight: 600;
  }

  .settings-nav > .nav-group-title:first-child {
    padding-top: 2px;
  }

  .nav-item {
    display: flex;
    width: 100%;
    font: inherit;
    text-align: left;
    background: transparent;
    border: 0;
    &:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: -2px; }
    align-items: center;
    min-height: var(--app-nav-row-h);
    box-sizing: border-box;
    padding: 0 var(--app-space-3);
    margin-bottom: 2px;
    border-radius: var(--app-radius-pill);
    cursor: pointer;
    transition: background-color var(--app-motion-base) ease, color var(--app-motion-base) ease;
    font-size: var(--app-text-base);
    color: var(--td-text-color-primary);
    user-select: none;

    &:hover {
      background-color: var(--td-bg-color-container-hover);
      color: var(--td-text-color-primary);
    }

    &.active {
      background-color: var(--app-surface);
      box-shadow: var(--app-elev-1), 0 0 0 1px var(--app-line);
      color: var(--app-ink);
      font-weight: 600;
    }
  }

  .nav-icon {
    margin-right: var(--app-space-2);
    font-size: var(--app-text-xl);
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    color: inherit;

    &.nav-icon-img {
      width: 16px;
      height: 16px;
    }

  }

  .nav-label {
    flex: 1;
  }

  .nav-badge {
    flex-shrink: 0;
    margin-left: 2px;
    padding: 0 6px;
    border-radius: var(--app-radius-md);
    background: var(--td-bg-color-secondarycontainer);
    color: var(--td-text-color-secondary);
    font-size: var(--app-text-xs);
    line-height: 16px;
    font-weight: 500;
    text-align: center;

    &.nav-badge-count {
      min-width: 20px;
    }
  }

  .settings-content {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
    background-color: var(--td-bg-color-container);
  }

  // 既是滚动容器，也是 flex 列：消费方的 .content-wrapper 想自己滚动时设 flex:1 + overflow:auto，
  // 想让整块内容随页面滚动时保持自然高度即可。
  .settings-body {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow-y: auto;

    &::-webkit-scrollbar {
      width: 6px;
    }

    &::-webkit-scrollbar-track {
      background: var(--td-bg-color-container);
    }

    &::-webkit-scrollbar-thumb {
      background: var(--td-gray-color-5);
      border-radius: var(--app-radius-xs);
    }

    &::-webkit-scrollbar-thumb:hover {
      background: var(--td-gray-color-6);
    }
  }

  .settings-footer {
    padding: var(--app-space-3) var(--app-space-10);
    border-top: 1px solid var(--app-line);
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 16px;
    flex-shrink: 0;
    background-color: var(--td-bg-color-container);
  }

  .settings-footer-note {
    margin: 0;
    margin-right: auto;
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: flex-start;
    gap: 6px;
    font-size: var(--app-text-md);
    line-height: 20px;
    color: var(--td-text-color-secondary);

    strong {
      margin-right: 4px;
      color: var(--td-text-color-primary);
      font-weight: 500;
    }

    &__icon {
      flex-shrink: 0;
      margin-top: 2px;
      font-size: var(--app-text-base);
      color: var(--td-success-color);
    }
  }

  .settings-footer-actions {
    display: flex;
    gap: 12px;
    flex-shrink: 0;
  }
}

@media (max-width: 720px), (pointer: coarse) {
  .settings-modal-shell .close-btn { width: 44px; height: 44px; top: 8px; right: 8px; }
}

// 窄屏：设置铺满全屏，分类导航改为顶部可横向滚动的一行。
@media (max-width: 720px) {
  .settings-modal-shell.settings-overlay { padding: 0; }
  .settings-modal-shell {
    .settings-modal { max-width: none; height: 100%; max-height: none; border: 0; border-radius: 0; }
    .close-btn { top: 2px; right: var(--app-space-2); }
    .settings-container { flex-direction: column; }
    .settings-sidebar { width: auto; border-right: 0; border-bottom: 1px solid var(--app-line); }
    .sidebar-header { min-height: 48px; padding: var(--app-space-2) var(--app-space-4) 0; }
    .settings-nav { display: flex; flex: none; gap: var(--app-space-1); overflow-x: auto; overflow-y: hidden; padding: var(--app-space-1) var(--app-space-3) var(--app-space-2); }
    .nav-group-title { display: none; }
    .nav-item { flex: none; width: auto; min-height: 44px; white-space: nowrap; margin-bottom: 0; }
    .settings-footer { padding: var(--app-space-3) var(--app-space-4); flex-wrap: wrap; gap: var(--app-space-2); }
  }
}

.settings-modal-shell-leave-active {
  transition: opacity var(--app-motion-base) ease;

  .settings-modal { transition: opacity var(--app-motion-base) ease; }
}

.settings-modal-shell-leave-to {
  opacity: 0;

  .settings-modal {
    opacity: 0;
  }
}

// One stable frame from first paint to the last tab. The content, not the
// window, owns vertical scrolling; a one-screen staff profile stays compact.
.bank-settings-overlay {
  &.settings-overlay { background: rgba(23, 26, 22, .30); }
  .settings-modal {
    max-width: 1320px;
    height: 820px;
    box-sizing: border-box;
    border-radius: var(--app-radius-overlay);
    box-shadow: var(--kx-shadow);
  }
  &.bank-settings-single {
    .settings-modal { max-width: 680px; height: 480px; }
    .settings-sidebar { display: none; }
  }
  .settings-modal:focus { outline: none; }
  .settings-sidebar { box-sizing: border-box; width: 204px; background: var(--kx-side); }
  .settings-content { background: var(--kx-paper); }
  .settings-nav, .settings-body { overscroll-behavior: contain; }
  .sidebar-title { font-size: var(--kx-profile-name); line-height: 24px; }
  .nav-group-title { color: var(--kx-sub); font: 500 var(--app-text-xs)/18px var(--kx-font); }
  .close-btn { transition-duration: var(--app-motion-instant); }
  .close-btn:focus-visible { outline-color: var(--kx-key); outline-offset: -2px; }
}
.bank-settings-overlay.settings-modal-shell-enter-active,
.bank-settings-overlay.settings-modal-shell-leave-active {
  transition: background-color var(--app-motion-base) var(--kx-ease);
  .settings-modal {
    transition: transform var(--app-motion-slow) var(--kx-ease), opacity var(--app-motion-slow) var(--kx-ease);
  }
}
.bank-settings-overlay.settings-modal-shell-leave-active {
  &, .settings-modal { transition-duration: var(--app-motion-fast); }
}
.bank-settings-overlay.settings-modal-shell-enter-from,
.bank-settings-overlay.settings-modal-shell-leave-to {
  &.settings-overlay { background-color: transparent; opacity: 1; }
  .settings-modal { transform: translateY(4px); opacity: 0; }
}
@media (min-width: 721px) {
  .bank-settings-overlay .sidebar-header { min-height: 68px; padding: 24px 24px 16px; }
}
@media (max-width: 1024px) {
  .bank-settings-overlay .settings-sidebar { width: 176px; }
}
@media (max-width: 720px) {
  .bank-settings-overlay {
    .settings-modal, &.bank-settings-single .settings-modal {
      max-width: none;
      height: 100%;
      border-radius: 0;
    }
    .close-btn { top: 8px; }
    .settings-sidebar { width: auto; }
    .settings-nav {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(108px, 1fr));
      align-content: start;
      max-height: 136px;
      overflow-x: hidden;
      overflow-y: auto;
    }
  }
}
@media (prefers-reduced-motion: reduce) {
  .settings-modal-shell-leave-active, .settings-modal-shell-leave-active .settings-modal,
  .bank-settings-overlay:is(.settings-modal-shell-enter-active, .settings-modal-shell-leave-active) {
    &, .settings-modal { transition: none; }
  }
}
</style>
