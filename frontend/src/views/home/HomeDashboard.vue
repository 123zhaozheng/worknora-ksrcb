<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bankSpace, useBankMe, type LibrarySummary, type Overview, type DocumentTasks } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ShelfIllustration from '@/components/bank/ShelfIllustration.vue'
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
  if (homeMode.value !== 'ask') return []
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
          <h1 id="home-heading">知识工作台</h1>
          <div v-if="!emptyOverview" class="launcher-controls">
            <div class="modes" role="group" :aria-label="t('bankHome.search.modeLabel')">
              <button v-for="mode in searchModes" :key="mode" type="button" :aria-pressed="homeMode === mode" @click="homeMode = mode">
                <KxzIcon :name="searchModeIcons[mode]" size="16px" aria-hidden="true" />
                {{ t(`bankHome.search.mode.${mode}`) }}
              </button>
            </div>
            <div class="scope" role="group" :aria-label="t('bankHome.search.scopeLabel')">
              <button v-for="space in scopes" :key="space" type="button" :aria-pressed="space === homeScope" @click="homeScope = space">
                {{ t(`bankHome.search.scope.${space}`) }}
              </button>
            </div>
          </div>
          <button id="home-search" type="button" class="ask" aria-haspopup="dialog" aria-controls="knowledge-search"
            @click="requestSearch('', homeScope, '', homeMode)">
            <KxzIcon name="search" :size="emptyOverview ? '16px' : '20px'" aria-hidden="true" />
            <span>{{ emptyOverview ? t('bankHome.topbar.search') : homePlaceholder }}</span>
            <kbd aria-hidden="true">{{ shortcutKey }}</kbd>
          </button>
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
        <ShelfIllustration />
        <h2 id="empty-heading">还没有可查的资料</h2>
        <p v-if="canCreatePersonal">新建个人知识库，放入第一份业务资料。</p>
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
        <div v-else-if="failed" class="empty" role="alert">
          <KxzIcon name="error-circle" size="24px" aria-hidden="true" />
          <strong>最近更新暂时无法加载</strong>
          <button type="button" class="text-link" @click="load">重试</button>
        </div>
        <div v-else-if="!recent.length" class="empty">
          <KxzIcon name="folder" size="32px" aria-hidden="true" />
          <strong>暂无可查看的知识库</strong>
          <RouterLink class="text-link" :to="{ name: 'plaza' }">浏览共享广场</RouterLink>
        </div>
        <div v-else class="panel updates">
          <div class="line captions" aria-hidden="true">
            <span>知识库</span><span class="document-count">文档</span><span>空间与归属</span>
            <span>共享状态</span><span>更新时间</span><span>我的权限</span>
          </div>
          <ul id="home-recent-items" class="update-list">
            <li v-for="item in expanded ? recent : recent.slice(0, 6)" :key="item.kb_id">
              <RouterLink :to="detail(item)" class="line entry" :title="item.name">
                <span class="name">
                  <KxzIcon :name="item.type === 'faq' ? 'chat' : 'folder'" size="18px" aria-hidden="true" />
                  <strong>{{ item.name }}</strong>
                </span>
                <span class="document-count">{{ item.document_count }} 篇</span>
                <span class="owner">{{ t(`bankHome.search.scope.${item.space}`) }}<template v-if="department(item)"> · {{ department(item) }}</template></span>
                <span>{{ shareStateOf(item, t).label }}</span>
                <time :datetime="item.updated_at || undefined" :title="item.updated_at">{{ formatUpdated(item.updated_at, t) || '—' }}</time>
                <span class="access"><AccessLevelTag :level="item.my_level" exact hint /></span>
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
        <header class="section-head todo-heading"><h2 id="todo-heading">待我处理</h2></header>
        <div class="panel todo-list">
          <RouterLink v-if="me?.pending_approvals" class="todo" :to="{ name: 'approvals' }">
            <span class="todo-icon"><KxzIcon name="task-checked" size="18px" aria-hidden="true" /></span>
            <div class="todo-title">
              <strong>{{ approves ? '待我审批' : '我的申请' }}</strong>
            </div>
            <span v-if="approves" class="pending">{{ me.pending_approvals }} 项</span>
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
  background: var(--kx-bg);
  color: var(--kx-ink);
  font: 400 var(--app-text-base)/22px var(--kx-font);
  letter-spacing: 0;
}
.home-inner {
  box-sizing: border-box;
  max-width: 1184px;
  padding: 32px;
  margin-inline: auto;
  container-type: inline-size;
}
h1, h2, p, ul { margin: 0; padding: 0; }
h1 { font: 600 var(--app-text-4xl)/32px var(--kx-font); }
h2, .empty strong { font: 600 var(--app-text-lg)/24px var(--kx-font); }
.home :where(button, a) { color: inherit; font: inherit; text-decoration: none; }
.home :where(button) { border: 0; background: transparent; cursor: pointer; }
.home :is(button, a):focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.launcher-controls, .launcher--empty .search-box, .section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  flex-wrap: wrap;
}
.launcher-controls { margin-top: 24px; }
.ask {
  display: flex;
  align-items: center;
  width: 100%;
  height: 56px;
  margin-top: 12px;
  padding: 0 16px;
  gap: 12px;
  border: 1px solid var(--kx-edge);
  border-radius: var(--app-radius-xl);
  background: var(--kx-paper);
  color: var(--kx-note);
  text-align: left;
  font-size: var(--app-text-label);
  transition: border-color var(--app-motion-instant) var(--kx-ease);
}
.ask:hover { border-color: var(--kx-sub); }
.ask :deep(svg) { flex: none; color: var(--kx-jade); }
.ask span, .name strong, .line > span, .suggestions button, .todo-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
kbd {
  margin-left: auto;
  box-sizing: border-box;
  height: 20px;
  padding: 0 5px;
  border: 1px solid var(--kx-line);
  border-radius: var(--app-radius-xs);
  font: 400 var(--app-text-xs)/18px var(--kx-font);
}
.launcher--empty .ask, .browse, .text-link {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  width: auto;
  height: 36px;
  margin-top: 0;
  padding: 0 12px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--kx-edge);
  background: var(--kx-paper);
  color: var(--kx-ink);
  font: 500 var(--app-text-base)/22px var(--kx-font);
}
.suggestions {
  display: flex;
  align-items: center;
  gap: 4px 16px;
  flex-wrap: wrap;
  margin-top: 12px;
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  color: var(--kx-note);
}
.suggestions span { margin-right: -8px; }
.suggestions button { max-width: 100%; padding: 0 4px; min-height: 28px; color: var(--kx-sub); }
.suggestions button:hover { color: var(--kx-jade); text-decoration: underline; text-underline-offset: 4px; }
.section-head { min-height: 32px; margin: 24px 0 8px; }
.quiet-button, .todo-actions a, .go {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0 8px;
  min-height: 32px;
  border-radius: var(--app-radius-sm);
  color: var(--kx-sub);
  font: 400 var(--app-text-sm)/20px var(--kx-font);
}
.panel, .no-tasks {
  background: var(--kx-paper);
  border: 1px solid var(--kx-line);
  border-radius: var(--app-radius-xl);
  overflow: hidden;
}
.update-list { list-style: none; }
.line {
  display: grid;
  grid-template-columns: minmax(0,1.7fr) minmax(64px,.56fr) minmax(0,1.55fr) minmax(116px,1fr) minmax(88px,.75fr) minmax(84px,.6fr);
  align-items: center;
  padding: 0 16px;
  gap: 16px;
  color: var(--kx-sub);
  font: 400 var(--app-text-sm)/20px var(--kx-font);
  font-variant-numeric: tabular-nums;
}
.captions { height: 36px; color: var(--kx-note); font-size: var(--app-text-xs); line-height: 18px; }
.entry { box-sizing: border-box; min-height: 48px; }
.entry, .todo + .todo, .todo + .task-loading, .todo + .todo-error { border-top: 1px solid var(--kx-line); }
.entry, .todo, .todo-actions a, .quiet-button { transition: background var(--app-motion-instant) var(--kx-ease); }
.entry:hover, a.todo:hover, .todo-actions a:hover, .quiet-button:hover, .text-link:hover { background: var(--kx-hover); }
.home :is(.entry, .todo):focus-visible { outline-offset: -2px; }
.entry:focus-visible .name strong { overflow-wrap: anywhere; white-space: normal; }
.name, .go, .todo, .todo-actions { display: flex; align-items: center; gap: 8px; }
.name, .todo-icon { color: var(--kx-jade); }
.name :deep(svg), .go { flex: none; }
.name strong, .todo-title strong { color: var(--kx-ink); font: 500 var(--app-text-base)/22px var(--kx-font); }
.todo { box-sizing: border-box; padding: 8px 16px; min-height: 48px; }
.go, .todo-actions { margin-left: auto; }
.go { gap: 4px; }
.todo-icon { display: inline-flex; }
.todo-actions { flex-wrap: wrap; }
.pending, .todo-actions span { font: 500 var(--app-text-xs)/18px var(--kx-font); color: var(--kx-warn); font-variant-numeric: tabular-nums; }
.no-tasks { margin-top: 24px; color: var(--kx-note); }
.empty {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  justify-content: center;
  min-height: 168px;
  color: var(--kx-sub);
}
.first-use { min-height: min(62vh, 560px); }
.first-use h2 { margin-top: 8px; color: var(--kx-ink); }
.browse {
  box-sizing: border-box;
  margin-top: 12px;
  color: var(--kx-paper);
  background: var(--kx-ink);
  border-color: var(--kx-ink);
  transition: transform var(--app-motion-instant) var(--kx-ease);
}
.browse:hover { transform: translateY(-1px); }
.browse:active { transform: translateY(1px) scale(.985); transition-duration: var(--app-motion-press); }
.todo-error { min-height: 64px; flex-direction: row; }
.loading, .task-loading { display: grid; gap: 8px; padding: 16px; }
.app-skeleton { height: 12px; border-radius: var(--app-radius-sm); }
@media (max-height: 800px) {
  .launcher-controls, .no-tasks, .todo-heading { margin-top: 16px; }
  .ask { height: 48px; }
  .suggestions { margin-top: 8px; }
  .entry { min-height: 44px; }
}
@media (max-width: 1180px) { .home-inner { padding: 24px; } }
@media (max-width: 1023px) { .home-inner { padding-inline: 16px; } }
@container (max-width: 800px) {
  .captions, kbd { display: none; }
  .entry {
    grid-template-columns: minmax(0,1fr) auto;
    gap: 4px 12px;
    padding: 12px 16px;
  }
  li:first-child .entry { border-top: 0; }
  .access { grid-column: 2; grid-row: 1; }
  .owner { grid-column: 1; grid-row: 2; }
  .document-task { flex-wrap: wrap; }
  .todo-actions { flex-basis: 100%; }
}
@media (pointer: coarse), (max-width: 720px) {
  .launcher--empty .ask, .browse, .text-link, .suggestions button, .quiet-button, .todo-actions a { min-height: 44px; }
}
</style>
