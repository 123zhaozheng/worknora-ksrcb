<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bankSpace, useBankMe, type LibrarySummary, type Overview, type DocumentTasks } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ShareStateDot from '@/components/bank/ShareStateDot.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import { searchModeIcons } from './searchControls'
import { useAuthStore } from '@/stores/auth'
import { useLibraryActions } from '@/views/platform/libraryActions'
import { formatUpdated, shareStateOf, visibleLibrary } from '@/views/spaces/libraryDisplay'
import { homeMode, homeScope, requestSearch, shortcutKey } from './searchFocus'
import { scopes, searchModes } from './useKnowledgeSearch'

const { t } = useI18n()
const auth = useAuthStore()
const { me } = useBankMe()
const { libraryRevision, createPersonal } = useLibraryActions()
const overview = ref<Overview>()
const tasks = ref<DocumentTasks[]>([])
const expanded = ref(false)
const loading = ref(true)
const failed = ref(false)
const tasksFailed = ref(false)
const tasksLoading = ref(false)
const taskKinds = [
  { key: 'review', label: '待复核' }, { key: 'pending', label: '待确认' }, { key: 'expiring', label: '30 天内到期' },
] as const
const detail = (item: { kb_id: string }) => ({ name: 'knowledgeBaseDetail', params: { kbId: item.kb_id } })
const recent = computed(() => (overview.value?.recent ?? []).filter(visibleLibrary))
const emptyOverview = computed(() => {
  const data = overview.value
  return !!data && !loading.value && !failed.value && !recent.value.length &&
    data.personal.total === 0 && data.department.total === 0 && data.plaza.total === 0
})
const canCreatePersonal = computed(() => auth.hasRole('contributor'))
const approves = computed(() => (me.value ? me.value.is_system_admin : auth.isSystemAdmin) ||
  (me.value?.administered_departments?.length ?? 0) > 0)
const noTasks = computed(() => !!me.value && !me.value.pending_approvals &&
  !tasksLoading.value && !tasksFailed.value && !tasks.value.length)
const questions = computed(() => {
  const items = homeScope.value === 'all' ? recent.value : overview.value?.[homeScope.value]?.items ?? []
  // FAQ entries are chunks, not documents. Don't promise an answer when the
  // overview lacks an entry count, or make extra calls just for a suggestion.
  return items.filter(item => visibleLibrary(item) && (item.type === 'faq'
    ? 'chunk_count' in item && typeof item.chunk_count === 'number' && item.chunk_count > 0
    : item.document_count > 0)).slice(0, 3).map(item => ({
    keyword: item.name,
    text: item.type === 'faq' || item.name.endsWith('话术') ? `${item.name}有哪些？` : `${item.name}有哪些要点？`,
  }))
})
function department(item: LibrarySummary) {
  return item.owner.department_name || (item.owner.user_id === me.value?.user_id && me.value?.department?.name)
    || (item.space === 'department' && overview.value?.department.department?.name) || ''
}
const homePlaceholder = computed(() => t(`bankHome.search.placeholder.${homeMode.value}`))

let request: AbortController | undefined
function load() {
  request?.abort()
  request = new AbortController()
  const { signal } = request
  loading.value = tasksLoading.value = true
  failed.value = tasksFailed.value = expanded.value = false
  overview.value = undefined
  tasks.value = []
  void bankSpace.overview(signal).then(data => {
    if (!signal.aborted) overview.value = data
  }).catch(() => { if (!signal.aborted) failed.value = true })
    .finally(() => { if (!signal.aborted) loading.value = false })
  void bankSpace.documentTasks(signal).then(data => {
    if (!signal.aborted) tasks.value = data
  }).catch(() => { if (!signal.aborted) tasksFailed.value = true })
    .finally(() => { if (!signal.aborted) tasksLoading.value = false })
}
watch([() => auth.currentUserId, libraryRevision], load, { immediate: true })
onBeforeUnmount(() => {
  request?.abort()
  homeScope.value = 'all'
  homeMode.value = 'ask'
})
</script>

<template>
  <main class="home" aria-labelledby="home-heading">
    <div class="home-inner">
      <div class="launcher" :class="{ 'launcher--empty': emptyOverview }">
        <div class="search-box">
          <div class="launcher-heading">
            <h1 id="home-heading">知识工作台</h1>
            <div v-if="!emptyOverview" class="modes" role="group" :aria-label="t('bankHome.search.modeLabel')">
              <button v-for="mode in searchModes" :key="mode" type="button" :aria-pressed="homeMode === mode" @click="homeMode = mode">
                <KxzIcon :name="searchModeIcons[mode]" size="16px" aria-hidden="true" />
                {{ t(`bankHome.search.mode.${mode}`) }}
              </button>
            </div>
          </div>
          <div class="search-body">
            <button id="home-search" type="button" class="ask" aria-haspopup="dialog" aria-controls="knowledge-search"
              @click="requestSearch('', homeScope, '', homeMode)">
              <KxzIcon name="search" size="20px" aria-hidden="true" />
              <span>{{ emptyOverview ? t('bankHome.topbar.search') : homePlaceholder }}</span>
              <kbd aria-hidden="true">{{ shortcutKey }}</kbd>
            </button>
            <div v-if="!emptyOverview" class="scope" role="group" :aria-label="t('bankHome.search.scopeLabel')">
              <button v-for="space in scopes" :key="space" type="button" :aria-pressed="space === homeScope" @click="homeScope = space">
                {{ t(`bankHome.search.scope.${space}`) }}
              </button>
            </div>
          </div>
        </div>
        <div v-if="questions.length" class="suggestions" aria-label="推荐问题">
          <span>试试问</span>
          <button v-for="question in questions" :key="question.keyword" type="button" :title="question.text"
            @click="requestSearch(question.keyword, homeScope, question.text)">
            {{ question.text }}
          </button>
        </div>
      </div>

      <section v-if="emptyOverview" class="empty first-use" aria-labelledby="empty-heading">
        <KxzIcon name="folder-open" size="32px" aria-hidden="true" />
        <h2 id="empty-heading">还没有可查的资料</h2>
        <button v-if="canCreatePersonal" type="button" class="browse" @click="createPersonal">{{ t('bankHome.nav.newPersonal') }}</button>
        <RouterLink v-else class="browse" :to="{ name: 'spaceLibraries', params: { space: 'personal' } }">{{ t('bankHome.nav.personal') }}</RouterLink>
      </section>
      <section v-else aria-labelledby="recent-heading" :aria-busy="loading">
        <header class="section-head">
          <h2 id="recent-heading">最近更新</h2>
          <button v-if="recent.length > 6" type="button" class="quiet-button" @click="expanded = !expanded"
            aria-controls="home-recent-items" :aria-expanded="expanded">
            {{ expanded ? '收起' : '查看全部' }}
            <KxzIcon :name="expanded ? 'chevron-up' : 'chevron-down'" size="16px" aria-hidden="true" />
          </button>
        </header>
        <div v-if="loading" class="panel loading" role="status" aria-label="正在加载最近更新">
          <div v-for="index in 4" :key="index" class="app-skeleton" aria-hidden="true" />
        </div>
        <div v-else-if="failed" class="panel empty" role="alert">
          <KxzIcon name="error-circle" size="24px" aria-hidden="true" />
          <strong>最近更新暂时无法加载</strong>
          <button type="button" class="text-link" @click="load">重试</button>
        </div>
        <div v-else-if="!recent.length" class="panel empty">
          <KxzIcon name="folder" size="32px" aria-hidden="true" />
          <strong>暂无可查看的知识库</strong>
          <RouterLink class="text-link" :to="{ name: 'plaza' }">浏览共享广场</RouterLink>
        </div>
        <div v-else class="panel updates">
          <div class="line captions" aria-hidden="true">
            <span>知识库</span><span class="document-count">文档</span><span>空间 / 所属部门</span>
            <span>共享状态</span><span>更新时间</span><span>我的权限</span>
          </div>
          <ul id="home-recent-items" class="update-list">
            <li v-for="item in expanded ? recent : recent.slice(0, 6)" :key="item.kb_id">
              <RouterLink :to="detail(item)" class="line entry">
                <span class="name">
                  <KxzIcon :name="item.type === 'faq' ? 'chat' : 'folder'" size="18px" aria-hidden="true" />
                  <strong>{{ item.name }}</strong>
                </span>
                <span class="document-count">{{ item.document_count }} 篇</span>
                <span class="owner">{{ t(`bankHome.search.scope.${item.space}`) }}<template v-if="department(item)"> · {{ department(item) }}</template></span>
                <ShareStateDot v-bind="shareStateOf(item, t)" />
                <time :datetime="item.updated_at || undefined" :title="item.updated_at">{{ formatUpdated(item.updated_at, t) || '—' }}</time>
                <span class="access"><AccessLevelTag :level="item.my_level" hint /></span>
              </RouterLink>
            </li>
          </ul>
        </div>
      </section>

      <RouterLink v-if="noTasks" class="todo no-tasks" :to="{ name: 'approvals' }">
        <KxzIcon name="task-checked" size="18px" aria-hidden="true" />
        <span>暂无待办</span>
        <span class="go">{{ approves ? '审批中心' : '我的申请' }} <KxzIcon name="chevron-right" size="16px" aria-hidden="true" /></span>
      </RouterLink>
      <section v-else aria-labelledby="todo-heading" :aria-busy="tasksLoading">
        <header class="section-head"><h2 id="todo-heading">待我处理</h2></header>
        <div class="panel todo-list">
          <RouterLink class="todo" :to="{ name: 'approvals' }">
            <span class="todo-icon"><KxzIcon name="task-checked" size="18px" aria-hidden="true" /></span>
            <div class="todo-title">
              <strong>{{ approves ? '待我审批' : '我的申请' }}</strong>
            </div>
            <StatusBadge v-if="approves && me?.pending_approvals" :label="`${me.pending_approvals} 项`" tone="pending" />
            <span class="go">审批中心 <KxzIcon name="chevron-right" size="16px" aria-hidden="true" /></span>
          </RouterLink>
          <div v-if="tasksLoading" class="task-loading" role="status" aria-label="正在加载文档待办">
            <div class="app-skeleton" aria-hidden="true" />
          </div>
          <div v-else-if="tasksFailed" class="empty todo-error" role="alert">
            <span>文档待办暂时无法加载</span>
            <button type="button" class="text-link" @click="load">重试</button>
          </div>
          <div v-for="item in tasks" :key="item.kb_id" class="todo document-task">
            <span class="todo-icon"><KxzIcon name="file" size="18px" aria-hidden="true" /></span>
            <div class="todo-title"><strong>{{ item.name }}</strong></div>
            <div class="todo-actions">
              <template v-for="kind in taskKinds" :key="kind.key">
                <RouterLink v-if="item[kind.key]" :to="{ ...detail(item), query: { tab: 'management', docFilter: kind.key } }">
                  {{ kind.label }} <span>{{ item[kind.key] }} 篇</span>
                  <KxzIcon name="chevron-right" size="14px" aria-hidden="true" />
                </RouterLink>
              </template>
            </div>
          </div>
        </div>
      </section>
    </div>
  </main>
</template>

<style scoped src="./searchControls.css"></style>
<style scoped>
.home {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  padding: var(--app-space-6);
  background: var(--app-bg);
  color: var(--app-ink);
}
.home-inner {
  width: 100%;
  max-width: 1040px;
  margin-inline: auto;
  container-type: inline-size;
}
h1 {
  margin: 0;
  font-size: var(--app-page-title);
  line-height: 1.4;
  font-weight: 600;
}
.home :where(button, a) { color: inherit; font: inherit; text-decoration: none; }
.home :where(button) { cursor: pointer; }
.home :is(button, a):focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.launcher { margin-block-end: var(--app-space-6); }
.search-box, .launcher-heading { display: grid; justify-items: start; gap: var(--app-space-3); }
.launcher-heading { gap: var(--app-space-4); }
.launcher .search-body, .suggestions { width: 100%; max-width: 760px; }
.launcher--empty .search-box { grid-template-columns: 1fr auto; align-items: center; }
.home .launcher--empty .ask {
  min-height: 36px;
  gap: var(--app-space-2);
  padding: 0 var(--app-space-2);
  color: var(--app-ink-2);
  font-size: var(--app-text-base);
  border-radius: var(--app-radius-md);
  border-color: var(--app-line);
}
.search-body { display: grid; gap: var(--app-space-2); justify-items: start; }
.home .ask {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  width: 100%;
  min-height: 48px;
  padding: var(--app-space-2) var(--app-space-4);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-xl);
  background: var(--app-surface);
  color: var(--app-ink);
  font-size: var(--app-text-lg);
  text-align: start;
  transition: background-color var(--app-motion-fast) var(--app-ease-out);
}
.home .ask:hover { background: var(--app-hover); }
.ask .t-icon { flex: none; color: var(--app-ink-2); }
.ask span { min-width: 0; overflow-wrap: anywhere; }
.ask kbd {
  flex: none;
  margin-inline-start: auto;
  padding-inline: var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
  color: var(--app-ink-2);
  font: 500 var(--app-text-sm)/22px var(--app-font-family);
  white-space: nowrap;
}
.suggestions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  margin-block-start: var(--app-space-2);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.suggestions > span { white-space: nowrap; }
.suggestions button {
  max-width: 100%;
  min-height: 28px;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-sm);
  background: transparent;
  font-size: var(--app-text-sm);
  text-align: start;
  overflow-wrap: anywhere;
}
.suggestions button:hover { background: var(--app-hover); }

.home section + section { margin-block-start: var(--app-space-6); }
.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  min-height: 32px;
  margin-block-end: var(--app-space-2);
}
.section-head h2 { margin: 0; color: var(--app-ink); font-size: var(--app-text-lg); line-height: 1.5; font-weight: 600; }
.home .quiet-button {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  min-height: 32px;
  padding: 0 var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-sm);
  background: transparent;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  white-space: nowrap;
}
.home .quiet-button:hover { background: var(--app-hover); color: var(--app-ink); }
.panel {
  min-width: 0;
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
}
.line {
  display: grid;
  grid-template-columns: minmax(0, 1.7fr) minmax(64px, .56fr) minmax(0, 1.55fr) minmax(116px, 1fr) minmax(88px, .75fr) minmax(84px, .6fr);
  align-items: center;
  gap: var(--app-space-4);
  min-height: 48px;
  padding: var(--app-space-1) var(--app-space-4);
  box-sizing: border-box;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.line > * { min-width: 0; }
.line .document-count { text-align: end; font-variant-numeric: tabular-nums; }
.captions {
  position: sticky;
  top: 0;
  z-index: 1;
  min-height: 36px;
  border-bottom: 1px solid var(--app-line);
  border-start-start-radius: var(--app-radius-lg);
  border-start-end-radius: var(--app-radius-lg);
  background: var(--app-sidebar);
}
.update-list { list-style: none; padding: 0; margin: 0; }
.update-list li + li { border-block-start: 1px solid var(--app-line); }
.home .entry {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.42;
  transition: background-color var(--app-motion-fast) var(--app-ease-out);
}
.update-list li:last-child .entry {
  border-end-start-radius: var(--app-radius-lg);
  border-end-end-radius: var(--app-radius-lg);
}
.home .entry:focus-visible { outline-offset: -2px; }
.home .entry > :deep(.share-state-dot) { justify-self: start; }
.entry:hover, .home a.todo:hover { background: var(--app-hover); }
.name { display: flex; align-items: center; gap: var(--app-space-2); }
.name .t-icon { flex: none; color: var(--app-ink-2); }
.name strong, .todo-title strong {
  min-width: 0;
  color: var(--app-ink);
  font-size: var(--app-text-base);
  font-weight: 600;
  overflow-wrap: anywhere;
}
.owner, .entry time { overflow-wrap: anywhere; }

.home .todo {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  min-height: 48px;
  padding: var(--app-space-2) var(--app-space-4);
  box-sizing: border-box;
  font-size: var(--app-text-sm);
  line-height: 1.5;
}
.todo:first-child {
  border-start-start-radius: var(--app-radius-lg);
  border-start-end-radius: var(--app-radius-lg);
}
.todo:last-child {
  border-end-start-radius: var(--app-radius-lg);
  border-end-end-radius: var(--app-radius-lg);
}
.home a.todo:focus-visible { outline-offset: -2px; }
.todo-list > * + * { border-block-start: 1px solid var(--app-line); }
.todo-icon {
  display: grid;
  place-items: center;
  flex: none;
  width: 32px;
  height: 32px;
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
  color: var(--app-ink-2);
}
.todo-title { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 var(--app-space-2); min-width: 0; }
.home .no-tasks {
  margin-top: var(--app-space-5);
  border-top: 1px solid var(--app-line);
  color: var(--app-ink-2);
  padding-inline: 0;
}
.home .no-tasks:hover { background: transparent; }
.no-tasks:hover .go { color: var(--app-ink); text-decoration: underline; text-underline-offset: 3px; }
.go {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  margin-inline-start: auto;
  color: var(--app-ink-2);
  white-space: nowrap;
}
.todo-actions {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
  margin-inline-start: auto;
}
.home .todo-actions a {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  min-height: 28px;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-sm);
  color: var(--app-ink-2);
  white-space: nowrap;
}
.home .todo-actions a:hover { background: var(--app-hover); color: var(--app-ink); }
.todo-actions a span { font-variant-numeric: tabular-nums; }
.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-2);
  min-height: 132px;
  padding: var(--app-space-4);
  color: var(--app-ink-2);
  text-align: center;
}
.empty strong { font-size: var(--app-text-base); color: var(--app-ink); }
.first-use {
  margin-top: var(--app-space-6);
  padding-block: clamp(64px, 13vh, 128px);
  border-block-start: 1px solid var(--app-line);
}
.first-use h2 { color: var(--app-ink); font-size: var(--app-text-lg); font-weight: 600; margin: 0; }
.home .browse {
  cursor: pointer;
  margin-top: var(--app-space-2);
  padding: 0 var(--app-space-4);
  border: 0;
  border-radius: var(--app-radius-md);
  background: var(--app-ink);
  color: var(--app-surface);
  font: 500 var(--app-text-base)/36px var(--app-font-family);
}
.home .browse:hover { background: var(--td-brand-color-hover); }
.home .text-link {
  display: inline-flex;
  align-items: center;
  min-height: 28px;
  padding: 0;
  border: 0;
  background: none;
  color: var(--app-ink);
  font-size: var(--app-text-sm);
  text-decoration: underline;
  text-underline-offset: 3px;
}
.todo-error { min-height: 48px; flex-direction: row; flex-wrap: wrap; }
.loading { display: grid; gap: var(--app-space-2); padding: var(--app-space-3) var(--app-space-4); }
.loading .app-skeleton, .task-loading .app-skeleton { height: 28px; }
.task-loading { padding: var(--app-space-2) var(--app-space-4); }

@container (max-width: 780px) {
  .updates .captions { display: none; }
  .home .entry { display: flex; flex-wrap: wrap; gap: var(--app-space-1) var(--app-space-3); padding: var(--app-space-2) var(--app-space-3); }
  .entry .name { flex-basis: 100%; }
  .entry .owner { max-width: 100%; }
}
@media (min-width: 721px) and (max-height: 800px) {
  .home { padding-block: var(--app-space-5); }
  .launcher { margin-block-end: var(--app-space-5); }
  .home section + section { margin-block-start: var(--app-space-5); }
}
@media (max-width: 720px) {
  .home { padding: var(--app-space-4); }
  h1 { font-size: var(--app-text-2xl); }
  .launcher { margin-block-end: var(--app-space-4); }
  .home .ask { padding-inline: var(--app-space-3); font-size: var(--app-text-base); }
  .ask kbd { display: none; }
  .home .browse { line-height: 44px; }
  .home .launcher--empty .ask, .home .suggestions button, .home .todo-actions a, .home .quiet-button { min-height: 44px; }
  .home .todo { flex-wrap: wrap; padding-inline: var(--app-space-3); gap: var(--app-space-2); }
  .home .no-tasks { padding-inline: 0; }
  .document-task .todo-title { flex: 1; }
  .todo-actions { flex-basis: 100%; justify-content: flex-start; margin-inline-start: 0; }
}
@media (max-width: 360px) {
  .todo-list .go { margin-inline-start: 40px; }
  .scope button { padding-inline: var(--app-space-2); }
}
@media (prefers-reduced-motion: reduce) {
  .home .ask, .home .entry { transition: none; }
}
</style>
