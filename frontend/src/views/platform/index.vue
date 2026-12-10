<template>
    <div class="main" :class="{ 'platform-compact-knowledge': compactKnowledge, 'library-workspace': libraryWorkspace }"
        ref="dropzone" :style="{ '--sidebar-width': `${uiStore.sidebarDisplayWidth}px` }">
        <header v-if="compactKnowledge" class="library-mobile-bar">
            <button ref="compactNavTrigger" type="button" class="platform-nav-trigger"
                :aria-label="t('menu.expandSidebar')" aria-haspopup="dialog" :aria-expanded="compactNavOpen"
                aria-controls="platform-knowledge-navigation" @click="openCompactNav"><t-icon name="menu" size="20px" /></button>
            <span>{{ t('libraryFrame.home') }}</span>
        </header>
        <div v-if="compactKnowledge && compactNavOpen" class="platform-nav-mask" aria-hidden="true"
            @click="closeCompactNav()" />
        <div id="platform-knowledge-navigation" ref="compactNav" class="platform-knowledge-navigation"
            :class="{ 'platform-knowledge-navigation--open': compactKnowledge && compactNavOpen }"
            :role="compactKnowledge && compactNavOpen ? 'dialog' : undefined"
            :aria-modal="compactKnowledge && compactNavOpen ? true : undefined"
            :aria-label="compactKnowledge && compactNavOpen ? t('menu.expandSidebar') : undefined"
            :aria-hidden="compactKnowledge && !compactNavOpen ? true : undefined"
            :inert="compactKnowledge && !compactNavOpen" @keydown="onCompactNavKey">
            <div v-if="compactKnowledge" class="platform-nav-heading">
                <button type="button" ref="compactNavClose" :aria-label="t('common.close')" :title="t('common.close')"
                    @click="closeCompactNav()"><t-icon name="close" size="20px" /></button>
            </div>
            <KnowledgeWorkspaceNav v-if="libraryWorkspace" :compact="compactKnowledge" @navigate="closeCompactNav()" />
            <Menu v-else />
        </div>
        <div v-if="isRouterAlive" class="platform-route-outlet" :inert="compactKnowledge && compactNavOpen">
            <RouterView />
        </div>
        <template v-if="!libraryWorkspace">
            <AssistantPanel />
            <AssistantLauncher />
            <AssistantPageBridge />
            <GlobalCommandPalette />
            <NewUserGuide />
        </template>
        <div class="upload-mask" v-show="ismask">
            <UploadMask></UploadMask>
        </div>
        <!-- 全局设置模态框，供所有 platform 子路由使用 -->
        <Settings v-if="uiStore.showSettingsModal || route.name === 'settings'" />
        <!-- 知识库文件上传进度浮层：上传队列放在 store 里，切换页面不中断 -->
        <UploadTasksPanel />
    </div>
</template>
<script setup lang="ts">
const Menu = defineAsyncComponent(() => import('@/components/menu.vue'))
import { computed, defineAsyncComponent, ref, onMounted, onUnmounted, nextTick, provide, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router'
import KnowledgeWorkspaceNav from './KnowledgeWorkspaceNav.vue'
import { isLibraryRoute } from './libraryRoutes'
import UploadMask from '@/components/upload-mask.vue'
const Settings = defineAsyncComponent(() => import('@/views/settings/Settings.vue'))
const GlobalCommandPalette = defineAsyncComponent(() => import('@/components/GlobalCommandPalette.vue'))
const AssistantPanel = defineAsyncComponent(() => import('@/components/assistant/AssistantPanel.vue'))
const AssistantLauncher = defineAsyncComponent(() => import('@/components/assistant/AssistantLauncher.vue'))
const AssistantPageBridge = defineAsyncComponent(() => import('@/components/assistant/AssistantPageBridge.vue'))
import UploadTasksPanel from '@/components/upload-tasks/UploadTasksPanel.vue'
const NewUserGuide = defineAsyncComponent(() => import('@/components/NewUserGuide.vue'))
import { useCommandPaletteStore } from '@/stores/commandPalette'
import { useChatResourcesStore } from '@/stores/chatResources'
import { useUIStore } from '@/stores/ui'
import { getKnowledgeBaseById } from '@/api/knowledge-base/index'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { collectDroppedFiles } from './collectDroppedFiles'
import { restoreDialogFocus, trapDialogTab, useCompactViewport } from '@/composables/useCompactViewport'

const route = useRoute();
const router = useRouter();
const commandPaletteStore = useCommandPaletteStore();
const uiStore = useUIStore();
let ismask = ref(false)
const { t } = useI18n();

// Preserve the desktop/native layout for unrelated routes. Both the normal
// knowledge screens and their future policy-scoped siblings share this shell.
const compact = useCompactViewport()
const libraryWorkspace = computed(() => isLibraryRoute(route.name))
provide('library:workspace', libraryWorkspace)
const compactKnowledge = computed(() => compact.value && libraryWorkspace.value)
const compactNavOpen = ref(false)
const compactNav = ref<HTMLElement | null>(null)
const compactNavTrigger = ref<HTMLButtonElement | null>(null)
const compactNavClose = ref<HTMLButtonElement | null>(null)
function openCompactNav() {
    if (!compactKnowledge.value || compactNavOpen.value) return
    compactNavOpen.value = true
    void nextTick(() => compactNavClose.value?.focus({ preventScroll: true }))
}
function closeCompactNav(restore = true) {
    if (!compactNavOpen.value) return
    compactNavOpen.value = false
    if (restore) void nextTick(() => restoreDialogFocus(compactNavTrigger.value))
}
function onCompactNavKey(event: KeyboardEvent) {
    if (!compactNavOpen.value || !compactNav.value || event.defaultPrevented) return
    if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        closeCompactNav()
    } else trapDialogTab(event, compactNav.value, compactNavClose.value)
}
watch(compactKnowledge, canShow => { if (!canShow) closeCompactNav(false) })
watch(() => route.path, () => closeCompactNav())

const isRouterAlive = ref(true)
const reloadApp = () => {
    isRouterAlive.value = false
    nextTick(() => {
        isRouterAlive.value = true
    })
}
provide('app:reload', reloadApp)

// 仅在 Wails 桌面端运行时拦截 Cmd/Ctrl+R：
// 桌面端没有浏览器地址栏，整页重载会白屏，所以用前端软刷新替代。
// 浏览器（含 Web 版 / 非 Lite 部署）里不拦截，交给浏览器做真正的整页刷新，
// 否则会出现左侧菜单、全局设置、Pinia store 等不随"刷新"一起重置的问题。
// @ts-ignore
const isWailsDesktop = typeof window !== 'undefined' && !!(window as any).runtime?.EventsOn

const handleGlobalKeyDown = (e: KeyboardEvent) => {
    if (!isWailsDesktop) return
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'r') {
        e.preventDefault()
        reloadApp()
    }
}

// 用于跟踪拖拽进入/离开的计数器，解决子元素触发 dragleave 的问题
let dragCounter = 0;

// 获取当前知识库ID
const getCurrentKbId = (): string | null => {
    return (route.params as any)?.kbId as string || null
}

const CHAT_DROP_ROUTE_NAMES = new Set(['chat', 'globalCreatChat', 'kbCreatChat']);

const isChatDropRoute = () => {
    return CHAT_DROP_ROUTE_NAMES.has(String(route.name || ''));
}

// 检查知识库初始化状态
const checkKnowledgeBaseInitialization = async (): Promise<boolean> => {
    const currentKbId = getCurrentKbId();
    
    if (!currentKbId) {
        MessagePlugin.error(t('knowledgeBase.missingId'));
        return false;
    }
    
    try {
        const kbResponse = await getKnowledgeBaseById(currentKbId);
        const kb = kbResponse.data;
        
        if (!kb.summary_model_id) {
            MessagePlugin.warning(t('knowledgeBase.notInitialized'));
            return false;
        }
        const strategy = kb.indexing_strategy;
        const needsEmbedding = !strategy || strategy.vector_enabled || strategy.keyword_enabled;
        if (needsEmbedding && !kb.embedding_model_id) {
            MessagePlugin.warning(t('knowledgeBase.notInitialized'));
            return false;
        }
        return true;
    } catch (error) {
        MessagePlugin.error(t('knowledgeBase.getInfoFailed'));
        return false;
    }
}


// isFileDrag distinguishes an OS file drag (the only thing the global upload
// drop zone cares about) from an in-app element drag such as the wiki
// folder/page drag-and-drop. Element drags carry only "text/*" types, never
// "Files", so we bail out and let the originating component handle the drop.
const isFileDrag = (event: DragEvent): boolean => {
    const types = event.dataTransfer?.types
    if (!types) return false
    return Array.from(types).includes('Files')
}

const shouldHandleGlobalFileDrag = (event: DragEvent): boolean => {
    if (!isFileDrag(event)) return false;
    // Keep the browser from opening dropped files, even outside upload pages.
    event.preventDefault();
    // Settings and its teleported skill drawers own their uploads. This runs
    // in document capture, before a local drop handler can stop propagation.
    const enabled = !uiStore.showSettingsModal && (
        isChatDropRoute() || (route.name === 'knowledgeBaseDetail' && !!getCurrentKbId())
    );
    if (!enabled) {
        dragCounter = 0;
        ismask.value = false;
    }
    return enabled;
}

// 全局拖拽事件处理
const handleGlobalDragEnter = (event: DragEvent) => {
    if (!shouldHandleGlobalFileDrag(event)) return;
    dragCounter++;
    if (event.dataTransfer) {
        event.dataTransfer.effectAllowed = 'all';
    }
    ismask.value = true;
}

const handleGlobalDragOver = (event: DragEvent) => {
    if (!shouldHandleGlobalFileDrag(event)) return;
    if (event.dataTransfer) {
        event.dataTransfer.dropEffect = 'copy';
    }
}

const handleGlobalDragLeave = (event: DragEvent) => {
    if (!shouldHandleGlobalFileDrag(event)) return;
    dragCounter--;
    if (dragCounter === 0) {
        ismask.value = false;
    }
}

const handleGlobalDrop = async (event: DragEvent) => {
    if (!shouldHandleGlobalFileDrag(event)) return;
    dragCounter = 0;
    ismask.value = false;

    const droppedFiles = await collectDroppedFiles(event);
    if (droppedFiles.length === 0) {
        MessagePlugin.warning(t('knowledgeBase.dragFileNotText'));
        return;
    }

    if (isChatDropRoute()) {
        event.stopPropagation();
        window.dispatchEvent(new CustomEvent('weknora:chat-file-drop', {
            detail: { files: droppedFiles }
        }));
        return;
    }
    
    const isInitialized = await checkKnowledgeBaseInitialization();
    if (!isInitialized) {
        return;
    }

    window.dispatchEvent(new CustomEvent('weknora:knowledge-file-drop', {
        detail: { kbId: getCurrentKbId(), files: droppedFiles }
    }));
}

// 组件挂载时添加全局事件监听器
onMounted(() => {
    document.addEventListener('dragenter', handleGlobalDragEnter, true);
    document.addEventListener('dragover', handleGlobalDragOver, true);
    document.addEventListener('dragleave', handleGlobalDragLeave, true);
    document.addEventListener('drop', handleGlobalDrop, true);
    if (isWailsDesktop) {
        window.addEventListener('keydown', handleGlobalKeyDown);
        // @ts-ignore
        window.runtime.EventsOn('app:reload', () => {
            reloadApp()
        })
    }
    // 支持通过 URL 查询参数打开全局命令面板，例如旧路径
    // /platform/knowledge-search?q=foo 重定向后携带 ?cmdk=foo
    maybeOpenCmdkFromRoute()
    if (!libraryWorkspace.value) void useChatResourcesStore().prefetchChatInput()
});

// 监听路由变化，兼容 SPA 内部跳转时的 ?cmdk= 参数
watch(() => route.query.cmdk, () => {
    maybeOpenCmdkFromRoute()
})

function maybeOpenCmdkFromRoute() {
    if (!('cmdk' in route.query)) return
    const q = String(route.query.cmdk ?? '')
    if (!libraryWorkspace.value) commandPaletteStore.openPalette(q)
    // 清除 query，避免回退/刷新时反复触发
    const newQuery = { ...route.query }
    delete (newQuery as any).cmdk
    if (libraryWorkspace.value && q) newQuery.q = q
    router.replace({ path: route.path, query: newQuery, hash: route.hash })
}

// 组件卸载时移除全局事件监听器
onUnmounted(() => {
    document.removeEventListener('dragenter', handleGlobalDragEnter, true);
    document.removeEventListener('dragover', handleGlobalDragOver, true);
    document.removeEventListener('dragleave', handleGlobalDragLeave, true);
    document.removeEventListener('drop', handleGlobalDrop, true);
    if (isWailsDesktop) {
        window.removeEventListener('keydown', handleGlobalKeyDown);
        // @ts-ignore
        if (window.runtime?.EventsOff) {
            // @ts-ignore
            window.runtime.EventsOff('app:reload')
        }
    }
    dragCounter = 0;
});
</script>
<style lang="less">
.main {
    display: flex;
    align-items: stretch;
    width: 100%;
    height: 100%;
    min-width: 600px;
    min-height: 0;
    /* 统一整页背景，让左侧菜单与右侧内容区视觉连贯 */
    background: var(--td-bg-color-container);
}

.library-workspace {
    --library-rail: #eceeec;
    --library-shelf: #f6f7f5;
    --library-active: #dceee1;
    --library-on-active: #225937;
    --library-line: #e0e5df;
    --library-ink: #202723;
    --library-muted: #59645e;
    --library-paper: #fff;
    background: var(--library-paper);
    min-width: 0;
}
html[theme-mode="dark"] .library-workspace {
    --library-rail: #202522; --library-shelf: #262b28; --library-active: #304c39;
    --library-on-active: #cff1d9; --library-line: #39423b; --library-ink: #e5ece7;
    --library-muted: #afbcb2; --library-paper: #1d211f;
}
.platform-knowledge-navigation { display: contents; }
.platform-nav-trigger, .platform-nav-heading { display: none; }
.platform-nav-trigger, .platform-nav-heading button {
    align-items: center;
    justify-content: center;
    gap: var(--app-space-1);
    min-height: 44px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-sm);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-primary);
    cursor: pointer;
}
.platform-nav-trigger:focus-visible, .platform-nav-heading button:focus-visible {
    outline: 2px solid var(--td-brand-color);
    outline-offset: 2px;
}

@media (max-width: 720px) {
    .main.platform-compact-knowledge {
        min-width: 0;
        flex-direction: column;
    }
    .platform-compact-knowledge .platform-nav-trigger {
        display: inline-flex;
        align-self: flex-start;
        margin: var(--app-space-1) var(--app-space-3) 0;
        padding: 0 var(--app-space-2);
    }
    .library-mobile-bar {display:flex;align-items:center;gap:6px;min-height:48px;padding:0 10px;box-sizing:border-box;
        border-bottom:1px solid var(--library-line);background:var(--library-shelf);color:var(--library-ink);font-weight:600}
    .library-mobile-bar .platform-nav-trigger {align-self:center;min-width:44px;margin:0;padding:0;border:0;background:transparent}
    .platform-nav-mask {
        position: fixed;
        inset: 0;
        z-index: 1900;
        background: var(--td-bg-color-mask);
    }
    .platform-compact-knowledge .platform-knowledge-navigation {
        position: fixed;
        inset: 0 auto 0 0;
        z-index: 1901;
        width: min(18rem, 90vw);
        display: flex;
        flex-direction: column;
        background: var(--td-bg-color-sidebar);
        transform: translateX(-105%);
        visibility: hidden;
        pointer-events: none;
        transition: transform var(--app-motion-base) ease, visibility 0s linear var(--app-motion-base);
    }
    .platform-compact-knowledge .platform-knowledge-navigation--open {
        transform: translateX(0);
        visibility: visible;
        pointer-events: auto;
        transition-delay: 0s;
    }
    .platform-compact-knowledge .platform-knowledge-navigation > .aside_box {
        flex: 1;
        width: 100%;
        min-height: 0;
    }
    .platform-compact-knowledge .platform-nav-heading {
        display: flex;
        justify-content: flex-end;
        padding: var(--app-space-2);
    }
    .platform-nav-heading button { display: inline-flex; min-width: 44px; }
}
@media (prefers-reduced-motion: reduce) {
    .platform-compact-knowledge .platform-knowledge-navigation { transition: none; }
}

/* 右侧路由区：占满剩余宽度与整列高度，并把 min-height:0 传给子页面以便内部 flex 滚动 */
.platform-route-outlet {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
}

.upload-mask {
    background-color: rgba(255, 255, 255, 0.8);
    position: fixed;
    width: 100%;
    height: 100%;
    z-index: 999;
    display: flex;
    justify-content: center;
    align-items: center;
}

img {
    -webkit-user-drag: none;
    -khtml-user-drag: none;
    -moz-user-drag: none;
    -o-user-drag: none;
    user-drag: none;
}
</style>
