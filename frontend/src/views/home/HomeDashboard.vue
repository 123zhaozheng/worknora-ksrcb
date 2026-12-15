<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bankSpace, useBankMe, type LibrarySummary, type Overview, type DocumentTasks } from '@/api/bankSpace'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import ShareStateDot from '@/components/bank/ShareStateDot.vue'
import { useAuthStore } from '@/stores/auth'
import { useLibraryActions } from '@/views/platform/libraryActions'
import { formatUpdated, shareStateOf, visibleLibrary } from '@/views/spaces/libraryDisplay'
import { homeMode, homeScope, requestSearch, shortcutKey } from './searchFocus'
import { scopes, searchModes } from './useKnowledgeSearch'

const { t } = useI18n()
const auth = useAuthStore()
const { me } = useBankMe()
const { libraryRevision } = useLibraryActions()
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
const questions = computed(() => {
  const items = homeScope.value === 'all' ? recent.value : overview.value?.[homeScope.value]?.items ?? []
  return items.filter(visibleLibrary).slice(0, 3).map(item => ({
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
  <main class="home app-enter" aria-label="知识工作台">
    <div class="home-inner">
      <div class="launcher">
        <div class="search-box">
          <div class="modes" role="group" :aria-label="t('bankHome.search.modeLabel')">
            <button v-for="mode in searchModes" :key="mode" type="button" :aria-pressed="homeMode === mode" @click="homeMode = mode">
              {{ t(`bankHome.search.mode.${mode}`) }}
            </button>
          </div>
          <button id="home-search" class="ask" aria-haspopup="dialog" aria-controls="knowledge-search"
            @click="requestSearch('', homeScope, '', homeMode)">
            <t-icon name="search" size="20px" />
            {{ homePlaceholder }}
            <kbd>{{ shortcutKey }}</kbd>
          </button>
          <div class="scope" role="group" :aria-label="t('bankHome.search.scopeLabel')">
            <button v-for="space in scopes" :key="space" :aria-pressed="space === homeScope" @click="homeScope = space">
              {{ t(`bankHome.search.scope.${space}`) }}
            </button>
          </div>
        </div>
        <div v-if="questions.length" class="suggestions" aria-label="推荐问题">
          <span>试试问</span>
          <button v-for="question in questions" :key="question.keyword" @click="requestSearch(question.keyword, homeScope, question.text)">
            {{ question.text }}
          </button>
        </div>
      </div>

      <section aria-labelledby="recent-heading">
        <header>
          <h2 id="recent-heading">最近更新</h2>
          <button v-if="recent.length > 6" @click="expanded = !expanded" :aria-expanded="expanded">
            {{ expanded ? '收起' : '查看全部' }} <t-icon :name="expanded ? 'chevron-up' : 'chevron-down'" />
          </button>
        </header>
        <div v-if="loading" class="loading" aria-label="正在加载"><div v-for="index in 4" :key="index" class="app-skeleton" /></div>
        <div v-else-if="failed" class="empty" role="alert">最近更新暂时无法加载 <button @click="load">重试</button></div>
        <div v-else-if="!recent.length" class="empty">
          <t-icon name="folder" /> 暂无可查看的知识库 <RouterLink :to="{ name: 'plaza' }">浏览共享广场</RouterLink>
        </div>
        <div v-else class="updates">
          <div class="line captions"><span>知识库</span><span>文档</span><span>空间 / 所属部门</span><span>共享状态</span><span>更新时间</span><span>我的权限</span></div>
          <RouterLink v-for="item in expanded ? recent : recent.slice(0, 6)" :key="item.kb_id" :to="detail(item)" class="line entry">
            <span class="name"><t-icon :name="item.type === 'faq' ? 'chat' : 'folder'" size="16px" /><strong :title="item.name">{{ item.name }}</strong></span>
            <span class="document-count">{{ item.document_count }} 篇</span>
            <span class="owner" :title="department(item)">{{ t(`bankHome.search.scope.${item.space}`) }}<template v-if="department(item)"> · {{ department(item) }}</template></span>
            <ShareStateDot v-bind="shareStateOf(item, t)" />
            <time :datetime="item.updated_at" :title="item.updated_at">{{ formatUpdated(item.updated_at, t) || '—' }}</time>
            <span class="access"><AccessLevelTag :level="item.my_level" hint /></span>
          </RouterLink>
        </div>
      </section>

      <section aria-labelledby="todo-heading">
        <header><h2 id="todo-heading">待我处理</h2></header>
        <RouterLink class="todo" :to="{ name: 'approvals' }">
          <t-icon name="task-checked" size="16px" />
          <strong>待我审批</strong>
          <span v-if="me?.pending_approvals" class="pending">{{ me.pending_approvals }} 项</span>
          <span v-else-if="me">暂无待审批事项</span>
          <span class="go">审批中心 <t-icon name="chevron-right" /></span>
        </RouterLink>
        <div v-if="tasksLoading" class="app-skeleton" aria-label="正在加载待办" />
        <div v-else-if="tasksFailed" class="empty">文档待办暂时无法加载 <button @click="load">重试</button></div>
        <div v-for="item in tasks" :key="item.kb_id" class="todo">
          <t-icon name="file" size="16px" /><strong>{{ item.name }}</strong>
          <template v-for="kind in taskKinds" :key="kind.key">
            <RouterLink v-if="item[kind.key]" :to="{ ...detail(item), query: { tab: 'management', docFilter: kind.key } }">
              {{ kind.label }} {{ item[kind.key] }} 篇
            </RouterLink>
          </template>
        </div>
      </section>
    </div>
  </main>
</template>

<style scoped>
.home{flex:1;min-width:0;min-height:0;overflow:auto;padding:var(--app-page-pad);background:var(--app-bg);color:var(--app-ink)}
.home-inner{max-width:1060px;margin:auto}
button,a{color:inherit;font:inherit;cursor:pointer;text-decoration:none}
button{border:0;background:none;padding:0}
:is(button,a):focus-visible{outline:2px solid var(--app-focus-border);outline-offset:2px}
.launcher{max-width:800px;margin:var(--app-space-4) auto var(--app-space-8)}
.search-box{border:1px solid var(--app-line-strong);border-radius:var(--app-radius-xl);background:var(--app-surface);transition:border-color var(--app-motion-fast)}
.search-box:hover{border-color:var(--app-ink-3)}
.ask,.scope,.suggestions,.name,.todo,.go,.empty,header,header button{display:flex;align-items:center;gap:var(--app-space-2)}
.ask{width:100%;gap:var(--app-space-3);min-height:58px;padding:0 var(--app-space-4);font-size:var(--app-text-xl);color:var(--app-ink-2);text-align:left;cursor:text}
kbd{margin-left:auto;font:500 var(--app-text-sm)/1.7 var(--app-font-family);padding:0 var(--app-space-2);border:1px solid var(--app-line-strong);border-radius:var(--app-radius-sm);background:var(--app-bg)}
.scope{gap:var(--app-space-1);padding:0 var(--app-space-3) var(--app-space-3)}
.modes{display:flex;align-items:center;gap:var(--app-space-1);padding:var(--app-space-3) var(--app-space-3) 0}
.modes button,.scope button,.suggestions button{min-height:28px;border-radius:var(--app-radius-pill);padding:0 var(--app-space-3);color:var(--app-ink-2);font-size:var(--app-text-sm);transition:background-color var(--app-motion-fast)}
.modes button[aria-pressed=true],.scope button[aria-pressed=true]{background:var(--app-selected);color:var(--app-ink);font-weight:600}
.suggestions{flex-wrap:wrap;margin-top:var(--app-space-3);font-size:var(--app-text-sm);color:var(--app-ink-3)}
.suggestions button{border:1px solid var(--app-line);border-radius:var(--app-radius-md);max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.suggestions button:hover,.modes button:hover,.scope button:hover,.entry:hover,a.todo:hover{background:var(--app-hover)}
section + section{margin-top:var(--app-space-6)}
header{justify-content:space-between;min-height:40px;border-bottom:1px solid var(--app-line)}
h2{font-size:var(--app-text-xl);font-weight:600;margin:0}
header button,.go,.empty,.todo{color:var(--app-ink-2)}
header button,.go{font-size:var(--app-text-sm)}
.line{display:grid;grid-template-columns:minmax(170px,1.7fr) .6fr 1.45fr 1fr .8fr 86px;gap:var(--app-space-3);align-items:center;padding-inline:var(--app-space-2);font-size:var(--app-text-sm);color:var(--app-ink-2);border-bottom:1px solid var(--app-line)}
.captions{min-height:34px;background:var(--app-surface)}
.entry,.todo{min-height:var(--app-row-h)}
.name,.owner,strong{min-width:0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
strong{font-size:var(--app-text-base);font-weight:500;color:var(--app-ink)}
.name :deep(svg),.todo :deep(svg){flex:none}
.todo{border-bottom:1px solid var(--app-line);padding:0 var(--app-space-2);flex-wrap:wrap}
.pending{color:var(--app-status-pending)}
.go{margin-left:auto;gap:var(--app-space-1)}
.todo a:hover,.empty a,.empty button,header button:hover{color:var(--app-ink);text-decoration:underline;text-underline-offset:3px}
.empty{min-height:80px;justify-content:center;flex-wrap:wrap}
.app-skeleton{height:36px;margin-block:var(--app-space-2)}
@media(max-width:1080px){
  .captions{display:none}
  .entry{grid-template-columns:minmax(0,1fr) auto auto;gap:var(--app-space-1) var(--app-space-2);padding-block:var(--app-space-2)}
  .owner{grid-area:2/1}.access{grid-area:1/3}.entry time{grid-area:2/3;justify-self:end}
}
@media(max-width:640px){
  .launcher{margin:0 auto var(--app-space-4)}
  .ask{padding:0 var(--app-space-3);gap:var(--app-space-2);font-size:var(--app-text-base)}
  .modes{padding:var(--app-space-1) var(--app-space-1) 0;flex-wrap:wrap}
  .scope{padding:0 var(--app-space-1) var(--app-space-1);flex-wrap:wrap}
  .modes button,.scope button{padding:0 var(--app-space-2);min-height:40px}
  .suggestions{overflow:auto;flex-wrap:nowrap}
  .suggestions>*{flex:none}
  .suggestions button{min-height:38px}
  kbd{display:none}
  .line{padding-inline:0;grid-template-columns:minmax(0,1fr) auto auto}
  .name{grid-column:1/3}
  .owner{grid-area:2/1/3/3}
  .document-count{grid-area:3/1}
  .entry :deep(.share-state-dot){grid-area:3/2/4/4;justify-self:end}
  .todo{padding:var(--app-space-2) 0}
}
</style>
