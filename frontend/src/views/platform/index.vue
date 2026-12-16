<template>
    <div class="main" :class="{ 'platform-compact-knowledge': compactKnowledge, 'library-workspace': libraryWorkspace }"
        ref="dropzone" :style="{ '--sidebar-width': `${uiStore.sidebarDisplayWidth}px` }">
        <header v-if="compactKnowledge" class="library-mobile-bar" :inert="compactNavOpen">
            <button ref="compactNavTrigger" type="button" class="platform-nav-trigger"
                :aria-label="t('menu.expandSidebar')" aria-haspopup="dialog" :aria-expanded="compactNavOpen"
                aria-controls="platform-knowledge-navigation" @click="openCompactNav"><KxzIcon name="menu" size="20px" /></button>
            <span class="library-mobile-brand"><BrandMark width="24" height="24" />{{ t('bankHome.brand') }}</span>
            <AppTopBar compact />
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
                    @click="closeCompactNav()"><KxzIcon name="close" size="20px" /></button>
            </div>
            <AppSidebar :compact="compactKnowledge" @navigate="closeCompactNav()" />
        </div>
        <div v-if="isRouterAlive" class="platform-route-outlet" :inert="compactKnowledge && compactNavOpen">
            <RouterView />
        </div>
        <div class="upload-mask" v-show="ismask">
            <UploadMask></UploadMask>
        </div>
        <!-- 全局设置模态框，供所有 platform 子路由使用 -->
        <Settings v-if="uiStore.showSettingsModal || route.name === 'settings'" />
        <!-- 新建个人知识库（原生创建流程）。详情页自己挂载同一编辑器，这里避开以免出现两份 -->
        <BankLibraryEditor v-if="route.name !== 'knowledgeBaseDetail'" :visible="uiStore.showKBEditorModal"
            :mode="uiStore.kbEditorMode" :kb-id="uiStore.currentKBId || undefined" :initial-type="uiStore.kbEditorType"
            @update:visible="(v: boolean) => { if (!v) uiStore.closeKBEditor() }" @success="onLibrarySaved" />
        <KnowledgeSearch />
        <DepartmentLibraryDialog />
        <!-- 知识库文件上传进度浮层：上传队列放在 store 里，切换页面不中断 -->
        <UploadTasksPanel />
    </div>
</template>
<script setup lang="ts">
import KxzIcon from '@/components/KxzIcon.vue'
import { computed, defineAsyncComponent, ref, onMounted, onUnmounted, nextTick, provide, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router'
import AppSidebar from './AppSidebar.vue'
import BrandMark from '@/components/BrandMark.vue'
import AppTopBar from './AppTopBar.vue'
import KnowledgeSearch from '@/views/home/KnowledgeSearch.vue'
import DepartmentLibraryDialog from './DepartmentLibraryDialog.vue'
import BankLibraryEditor from '@/views/knowledge/BankLibraryEditor.vue'
import { useLibraryActions } from './libraryActions'
import { useChatResourcesStore } from '@/stores/chatResources'
import UploadMask from '@/components/upload-mask.vue'
const Settings = defineAsyncComponent(() => import('@/views/settings/Settings.vue'))
import UploadTasksPanel from '@/components/upload-tasks/UploadTasksPanel.vue'
import { useUIStore } from '@/stores/ui'
import { useAuthStore } from '@/stores/auth'
import { getKnowledgeBaseById } from '@/api/knowledge-base/index'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { collectDroppedFiles } from './collectDroppedFiles'
import { restoreDialogFocus, trapDialogTab, useCompactViewport } from '@/composables/useCompactViewport'

const route = useRoute();
const router = useRouter();
const uiStore = useUIStore();
const authStore = useAuthStore();
const resources = useChatResourcesStore();
const { librariesChanged } = useLibraryActions();

// A personal library was created or renamed from the shell: refresh caches and
// list pages, and open a newly created library.
async function onLibrarySaved(id: string) {
    const created = uiStore.kbEditorMode === 'create'
    if (id) resources.invalidateKnowledgeBaseDetail(id)
    librariesChanged()
    void resources.ensureKnowledgeBases(true).catch(() => {})
    if (id && created) await router.push({ name: 'knowledgeBaseDetail', params: { kbId: id } })
}
let ismask = ref(false)
const { t } = useI18n();

// Preserve the desktop/native layout for unrelated routes. Both the normal
// knowledge screens and their future policy-scoped siblings share this shell.
const compact = useCompactViewport()
const libraryWorkspace = computed(() => true)
provide('library:workspace', libraryWorkspace)
const compactKnowledge = compact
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
        
        const strategy = kb.indexing_strategy;
        const needsEmbedding = !strategy || strategy.vector_enabled || strategy.keyword_enabled;
        if (!kb.summary_model_id || (needsEmbedding && !kb.embedding_model_id)) {
            MessagePlugin.warning(t(authStore.isSystemAdmin ? 'knowledgeBase.notInitialized' : 'knowledgeBase.modelSetupRequired'));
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
        route.name === 'knowledgeBaseDetail' && !!getCurrentKbId()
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
});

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
/* Chapters 02, 05 and 23 show effective access inline, without a status pill. */
:is(.home, .plaza, .palette) .status-badge.access-level {
    min-height: 22px;
    padding: 0;
    color: var(--kx-jade);
    background: transparent;
    font: 500 var(--app-text-xs)/18px var(--kx-font);
    svg { width: 14px; height: 14px; }
}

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
    --library-rail: var(--app-rail);
    --library-shelf: var(--app-sidebar);
    --library-active: var(--app-selected);
    --library-on-active: var(--app-on-selected);
    --library-line: var(--app-line);
    --library-hover: var(--app-hover);
    --library-ink: var(--app-ink);
    --library-muted: var(--app-ink-2);
    --library-paper: var(--app-bg);
    background: var(--library-paper);
    min-width: 0;
}
.platform-knowledge-navigation { display: contents; }
.platform-nav-trigger, .platform-nav-heading { display: none; }
.platform-nav-trigger, .platform-nav-heading button {
    align-items: center;
    justify-content: center;
    gap:var(--app-space-1);
    min-height: 44px;
    border: 1px solid var(--td-component-stroke);
    border-radius: var(--app-radius-sm);
    background: var(--td-bg-color-container);
    color: var(--td-text-color-primary);
    cursor: pointer;
}
.platform-nav-trigger:focus-visible, .platform-nav-heading button:focus-visible {
    outline: 2px solid var(--kx-key);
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
        margin:var(--app-space-1) var(--app-space-3) 0;
        padding:0 var(--app-space-2);
    }
    .library-mobile-bar {display:flex;align-items:center;gap:var(--app-space-2);min-height:56px;padding:0 var(--app-space-3);box-sizing:border-box;
        border-bottom:1px solid var(--library-line);background:var(--library-shelf);color:var(--library-ink);font-weight:600}
    .library-mobile-bar .platform-nav-trigger {align-self:center;min-width:44px;margin:0 0 0 calc(-1 * var(--app-space-2));padding:0;border:0;background:transparent;color:var(--app-ink-2)}
    .library-mobile-brand {display:inline-flex;align-items:center;gap:var(--app-space-2);font-size:var(--app-text-base)}
    .platform-nav-mask {
        position: fixed;
        inset: 0;
        z-index: 1900;
        background: #17191852;
    }
    .platform-compact-knowledge .platform-knowledge-navigation {
        position: fixed;
        inset: 0 auto 0 0;
        z-index: 1901;
        width: min(328px, 100vw);
        display: flex;
        flex-direction: column;
        background: var(--kx-side);
        transform: translateX(-105%);
        visibility: hidden;
        pointer-events: none;
        transition: transform var(--app-motion-base) var(--app-ease-out), visibility 0s linear var(--app-motion-base);
    }
    .platform-compact-knowledge .platform-knowledge-navigation--open {
        transform: translateX(0);
        visibility: visible;
        pointer-events: auto;
        transition-delay: 0s;
    }
    .platform-compact-knowledge .platform-knowledge-navigation > .app-sidebar {
        flex: 1;
        width: 100%;
        min-height: 0;
    }
    .platform-compact-knowledge .platform-nav-heading {
        display: flex;
        justify-content: flex-end;
        padding:var(--app-space-2);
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
    background: var(--kx-bg);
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
