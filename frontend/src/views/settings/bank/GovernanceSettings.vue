<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { bankSpace, atLeast, type DocumentTasks, type Grant, type LibrarySummary, type Space } from '@/api/bankSpace'
import { listKnowledgeFiles } from '@/api/knowledge-base'
import { useUIStore } from '@/stores/ui'
import AppTabs from '@/components/AppTabs.vue'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import AnswerSource from '@/components/bank/AnswerSource.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'
import { visibleLibrary } from '@/views/spaces/libraryDisplay'
import type { Answer } from '@/api/bankSpace'
import { useAuthStore } from '@/stores/auth'
import { citedSentences, missingParts, rankingNotice, type SourceDocument } from '@/views/home/evidence'
import { documentConcerns, grantConcern } from './governance'

type GrantRow = { kb: LibrarySummary; grant: Grant; reason: string }
type FileRow = { kb: LibrarySummary; file: SourceDocument; dates: ReturnType<typeof documentConcerns> }
const router = useRouter()
const ui = useUIStore()
const queue = shallowRef<DocumentTasks[]>([])
const grants = shallowRef<GrantRow[]>([])
const files = shallowRef<FileRow[]>([])
const stale = computed(() => files.value.filter(row => row.dates.overdue))
const unassigned = computed(() => files.value.filter(row => !row.dates.owner))
const undated = computed(() => files.value.filter(row => !row.dates.last && !row.dates.next).length)
const busy = ref(false)
const failures = ref(0)
const queueFailed = ref(false)
const inspected = ref(0)
const noScope = computed(() => !busy.value && !failures.value && !queueFailed.value && !inspected.value &&
  !queue.value.length && !grants.value.length && !files.value.length)
const historyVisible = ref(false)
const views = [
  { value: 'queue', label: '复核与筛查' },
  { value: 'history', label: '我的问答审计' },
] as const
const auth = useAuthStore()
const answerHistory = shallowRef<Answer[]>([])
const historyLoading = ref(false)
const historyFailed = ref(false)
const historyRefresh = ref(0)
watch([historyVisible, historyRefresh, () => auth.currentUserId, () => auth.effectiveTenantId], async (_, __, cleanup) => {
  answerHistory.value = []
  if (!historyVisible.value) return
  const request = new AbortController()
  cleanup(() => request.abort())
  historyLoading.value = true
  historyFailed.value = false
  try {
    const items = await bankSpace.answerHistory(request.signal)
    if (!request.signal.aborted) answerHistory.value = items
  } catch {
    if (!request.signal.aborted) historyFailed.value = true
  } finally {
    if (!request.signal.aborted) historyLoading.value = false
  }
}, { flush: 'sync' })
let controller: AbortController | undefined

async function collectLibraries(space: Space, signal: AbortSignal) {
  const rows: LibrarySummary[] = []
  for (let page = 1; !signal.aborted; page++) {
    const result = await bankSpace.libraries({ space, page, page_size: 100 }, signal)
    rows.push(...result.items)
    if (!result.items.length || rows.length >= result.total) break
  }
  return rows.filter(visibleLibrary)
}

async function load() {
  controller?.abort()
  controller = new AbortController()
  const { signal } = controller
  busy.value = true
  queueFailed.value = false
  failures.value = 0
  inspected.value = 0
  queue.value = []
  files.value = []
  grants.value = []
  const warnings: GrantRow[] = []
  const documents: FileRow[] = []
  const recordFailure = () => { if (!signal.aborted) failures.value++ }
  const spaces: Space[] = ['personal', 'department', 'plaza']
  const [tasks, policy, ...catalog] = await Promise.allSettled([
    bankSpace.documentTasks(signal), bankSpace.admin.settings(signal),
    ...spaces.map(space => collectLibraries(space, signal)),
  ] as const)
  if (signal.aborted) return
  if (tasks.status === 'fulfilled') queue.value = tasks.value.filter(item => item.review && visibleLibrary(item))
  else queueFailed.value = true
  if (policy.status === 'rejected') recordFailure()
  const byId = new Map<string, LibrarySummary>()
  for (const result of catalog) {
    if (result.status === 'rejected') { recordFailure(); continue }
    for (const item of result.value) if (atLeast(item.my_level, 'edit')) byId.set(item.kb_id, item)
  }
  const remaining = [...byId.values()]
  async function inspectNext() {
    while (!signal.aborted && remaining.length) {
      const kb = remaining.shift()!
      if (kb.my_level === 'manage' && policy.status === 'fulfilled') {
        try {
          const access = await bankSpace.access(kb.kb_id, signal)
          for (const grant of access.grants) {
            const reason = grantConcern(grant, policy.value)
            if (reason) warnings.push({ kb, grant, reason })
          }
        } catch { recordFailure() }
      }
      if (kb.type !== 'document' || !kb.review_enabled || !kb.document_count) continue
      try {
        let count = 0
        for (let page = 1; !signal.aborted; page++) {
          const result = await listKnowledgeFiles(kb.kb_id, { page, page_size: 100 }, { signal })
          if (!result.success || !Array.isArray(result.data)) throw new Error('文档列表不可用')
          const rows = result.data as SourceDocument[]
          if (!rows.length) break
          const notices = await bankSpace.notices(kb.kb_id, rows.map(file => file.id), signal, true)
          for (const file of rows) {
            const review = notices[file.id]?.review
            if (!review) continue
            documents.push({ kb, file, dates: documentConcerns(review) })
          }
          count += result.data.length
          if (!result.data.length || count >= result.total) break
        }
      } catch { recordFailure() }
    }
  }
  await Promise.all(Array.from({ length: 3 }, inspectNext))
  if (signal.aborted) return
  inspected.value = byId.size
  grants.value = warnings
  files.value = documents
  busy.value = false
}
void load()
onBeforeUnmount(() => controller?.abort())
function openLibrary(kbId: string, query: Record<string, string>) {
  ui.closeSettings()
  void router.push({ name: 'knowledgeBaseDetail', params: { kbId }, query })
}
function openSpace() {
  ui.closeSettings()
  void router.push({ name: 'spaceLibraries', params: { space: 'personal' } })
}
</script>

<template>
  <section class="governance">
    <header>
      <h2>知识治理</h2>
      <button class="refresh" type="button" :disabled="historyVisible ? historyLoading : busy"
        @click="historyVisible ? historyRefresh++ : load()">
        <KxzIcon name="refresh" size="16px" />{{ historyVisible ? '刷新记录' : '刷新队列' }}
      </button>
    </header>
    <AppTabs class="switcher" label="治理视图" panel-id="governance-panel" automatic :items="views"
      :value="historyVisible ? 'history' : 'queue'" @change="historyVisible = $event === 'history'" />
    <div id="governance-panel" role="tabpanel"
      :aria-labelledby="historyVisible ? 'governance-panel-tab-history' : 'governance-panel-tab-queue'">
      <template v-if="historyVisible">
        <p v-if="answerHistory.length">显示本人最近 20 次提问中仍可查看的记录。来源权限或版本变更后，相关记录可能隐藏。</p>
        <p v-if="historyLoading" role="status">正在核对来源权限…</p>
        <p v-else-if="historyFailed" role="alert">问答记录暂时不可用，请刷新重试。</p>
        <div v-else-if="!answerHistory.length" class="no-scope">
          <KxzIcon name="history" size="26px" aria-hidden="true" />
          <strong>暂无可查看的问答记录</strong>
          <t-button theme="primary" @click="ui.closeSettings(); router.push({name:'home'})">前往提问</t-button>
        </div>
        <details v-for="entry in answerHistory" :key="entry.id" class="record" :class="{restricted:entry.print_restricted}">
          <summary>{{ entry.question }} <time>{{ new Date(entry.time).toLocaleString('zh-CN', { hour12: false }) }}</time></summary>
          <dl>
            <dt>检索候选</dt><dd><div v-for="doc in entry.retrieved" :key="doc.id">{{ doc.title }} · {{ doc.library }} {{ doc.version }}
              <StatusBadge v-if="doc.classification !== undefined" :label="doc.classification || '未标注'" />
              <StatusBadge v-if="doc.overdue" label="周期复核逾期" />
            </div><span v-if="!entry.retrieved?.length">未命中</span></dd>
            <template v-if="rankingNotice(entry) || entry.partial || missingParts(entry)">
              <dt>检索状态</dt><dd>{{ rankingNotice(entry) }}{{ entry.partial ? '部分来源检索失败。' : '' }}{{ missingParts(entry) ? missingParts(entry) + '依据不足。' : '' }}</dd>
            </template>
            <dt>原文摘答</dt><dd><div v-for="(item, index) in citedSentences(entry)" :key="`${item.citation.chunk_id}:${item.citation.start}`">
              {{ item.citation.sentence }}
              <AnswerSource :doc="item.document" :citation="item.citation" :number="index + 1" :audit-id="entry.id" @navigate="ui.closeSettings()" />
            </div>
              <span v-if="!entry.citations.length">{{ entry.outcome === 'unavailable' ? '检索暂时不可用' : entry.outcome === 'related' ? '仅找到相关文档' : '未找到依据' }}</span>
            </dd>
            <dt>引用</dt><dd><div v-for="(item, index) in citedSentences(entry)" :key="`${item.citation.chunk_id}:${item.citation.start}`">
              <AnswerSource :doc="item.document" :citation="item.citation" :number="index + 1" :audit-id="entry.id" @navigate="ui.closeSettings()">
                {{ item.document.title }} {{ item.document.version }} <code>{{ item.citation.chunk_id }}</code>
              </AnswerSource>
            </div><span v-if="!entry.citations.length">无</span></dd>
            <dt>用户反馈</dt><dd>{{ entry.feedback || '未反馈' }}</dd>
          </dl>
          <PreviewWatermark v-if="entry.watermarked" />
        </details>
      </template>
      <div v-else-if="noScope" class="no-scope">
        <KxzIcon name="task-checked" size="26px" aria-hidden="true" />
        <strong>暂无可治理的知识库</strong>
        <t-button theme="primary" @click="openSpace">查看知识库</t-button>
      </div>
      <template v-else>
        <p v-if="busy" role="status">正在核对可管理的授权和文档…</p>
        <p v-else role="status">当前账号可编辑 {{ inspected }} 个知识库。仅检查可管理的授权和可编辑库中的文档。</p>
        <p v-if="failures" class="warning" role="alert">有 {{ failures }} 项数据未能读取，筛查结果可能不完整。请刷新重试。</p>
        <h3>入库复核队列<small v-if="!busy && !queueFailed">{{ queue.length }} 个库</small></h3>
        <div v-if="queueFailed" class="empty" role="alert">待办读取失败 <button @click="load">重试</button></div>
        <div v-else-if="!queue.length && !busy" class="empty"><KxzIcon name="task-checked" /> 当前没有需要你复核的文档。<button @click="openSpace">查看知识库</button></div>
        <div v-for="item in queue" :key="item.kb_id" class="queue">
          <KxzIcon name="book" size="20px" /><strong>{{ item.name }}</strong><span>{{ item.review }} 篇待复核</span>
          <button @click="openLibrary(item.kb_id, {tab:'management',docFilter:'review'})">进入复核<KxzIcon name="arrow-right" size="14px" /></button>
        </div>
        <div v-if="busy" class="queue-loading" aria-hidden="true" />
        <template v-else>
          <div class="group-title">
            <h3>需核对的授权<small>{{ grants.length }} 项</small></h3>
            <p>按广场权限上限与部门默认权限筛查。部门授权高于默认值时，需人工核对。</p>
          </div>
          <table aria-label="需核对的授权" class="grants" :class="{ vacant: !grants.length }">
            <thead v-if="grants.length"><tr><th>知识库</th><th>授权对象</th><th>当前权限</th><th>核对原因</th></tr></thead>
            <tbody>
              <tr v-for="row in grants" :key="row.grant.id">
                <td data-label="知识库"><button @click="openLibrary(row.kb.kb_id, {tab:'access'})">{{ row.kb.name }}<KxzIcon name="arrow-right" size="14px" /></button></td>
                <td data-label="授权对象">{{ row.grant.subject.name }}</td>
                <td data-label="当前权限"><AccessLevelTag :level="row.grant.level" exact /></td>
                <td data-label="核对原因" class="attention">{{ row.reason }}</td>
              </tr>
              <tr v-if="!grants.length"><td colspan="4">已读取的授权中暂无匹配项。<button @click="openSpace">查看知识库</button></td></tr>
            </tbody>
          </table>
          <template v-for="group in [{title:'长期未复核文档', rows:stale}, {title:'无责任人文档', rows:unassigned}]" :key="group.title">
            <div class="group-title">
              <h3>{{ group.title }}<small>{{ group.rows.length }} 篇</small></h3>
              <p v-if="group.rows === stale">仅检查开启复核提醒的知识库。按各库周期计算，超过下次复核日才标记。{{ undated ? `${undated} 篇缺少日期，未纳入判断。` : '' }}</p>
              <p v-else>仅列出开启提醒且文档与知识库均未指定责任人的条目。</p>
            </div>
            <table :aria-label="group.title" :class="{ vacant: !group.rows.length }">
              <thead v-if="group.rows.length"><tr><th>文档</th><th>所属知识库</th><th>上次复核</th><th>下次复核</th></tr></thead>
              <tbody>
                <tr v-for="row in group.rows" :key="row.file.id">
                  <td data-label="文档"><button @click="openLibrary(row.kb.kb_id, {knowledge_id:row.file.id})">{{ row.file.title || row.file.file_name || '未命名文档' }}<KxzIcon name="arrow-right" size="14px" /></button></td>
                  <td data-label="所属库">{{ row.kb.name }}</td>
                  <td data-label="上次复核">{{ row.dates.last || '—' }}</td>
                  <td data-label="下次复核" :class="{ attention: row.dates.overdue }">{{ row.dates.next || '—' }}</td>
                </tr>
                <tr v-if="!group.rows.length"><td colspan="4">已读取的文档中暂无匹配项。<button @click="openSpace">查看知识库</button></td></tr>
              </tbody>
            </table>
          </template>
        </template>
      </template>
    </div>
  </section>
</template>

<style scoped>
@media print { .record.restricted { display: none; } }
.governance {
  font: 400 14px/22px var(--kx-font);
  color: var(--kx-ink);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
header, .group-title, h3, .queue, .empty, button {
  display: flex;
  align-items: center;
  gap: 12px;
}
header, .group-title { justify-content: space-between; }
h2, h3, p, dd { margin: 0; }
h2 { font: 600 20px/28px var(--kx-font); letter-spacing: -.25px; }
h3 { font: 600 15px/24px var(--kx-font); }
[role=tabpanel] > h3, .group-title { margin: 20px 0 8px; }
.group-title p { max-width: 72%; }
strong { font-weight: 500; }
p, .empty, time, table, small { font-size: var(--app-text-sm); font-weight: 400; line-height: 20px; color: var(--kx-sub); }
small { color: var(--kx-note); }
.switcher { margin: 12px 0; }
.switcher :deep([aria-selected=false]) { font-weight: 400; }
button:where(:not(.t-button)) {
  gap: 4px; min-height: 28px; min-width: 0; padding: 0; border: 0;
  background: none; color: var(--kx-ink); font: inherit; cursor: pointer; text-align: left;
  overflow-wrap: anywhere;
}
button:focus-visible, summary:focus-visible { outline: 2px solid var(--kx-key); outline-offset: 2px; }
.empty button:hover, td button:hover { text-decoration: underline; text-underline-offset: 4px; }
.refresh, .queue button {
  flex: none; min-height: 32px; padding: 0 10px; gap: 6px;
  border: 1px solid var(--kx-edge); border-radius: var(--app-radius-sm);
  font: 500 13px/20px var(--kx-font); transition: transform var(--app-motion-instant) var(--kx-ease), background var(--app-motion-instant);
}
.refresh:disabled { opacity: .46; cursor: default; }
@media (hover:hover) {
  .refresh:enabled:hover, .queue button:hover { transform: translateY(-1px); background: var(--kx-hover); }
}
.refresh:enabled:active, .queue button:active { transform: translateY(1px) scale(.985); transition-duration: var(--app-motion-press); }
.queue, .record, table { border: 1px solid var(--kx-line); border-radius: var(--app-radius-xl); }
.queue { min-height: 60px; box-sizing: border-box; padding: 12px 16px; }
.queue + .queue { margin-top: 8px; }
.queue > .kxz-icon { color: var(--kx-jade); }
.queue span { color: var(--kx-sub); flex: none; }
.queue button, .empty button { margin-left: auto; }
.empty, table.vacant { border-inline: 0; border-radius: 0; border-block: 1px solid var(--kx-line); }
.empty, td[colspan] { padding: 12px 0; }
.queue-loading {
  margin: 20px 0 48px; height: 14px; border-radius: var(--app-radius-xs);
  background: var(--kx-side); box-shadow: 0 40px var(--kx-side);
}
.attention, [role=alert] { color: var(--kx-warn); }
[role=alert] { background: #f9f0e0; padding: 10px 12px; border-radius: var(--app-radius-lg); margin-top: 12px; }
:global(html[theme-mode=dark] .governance [role=alert]) { background: #3c3021; }
.record { position: relative; margin-top: 16px; padding-inline: 16px; }
summary { cursor: pointer; font-weight: 500; padding: 12px 0; }
time { float: right; }
dl { display: grid; grid-template-columns: 104px minmax(0, 1fr); gap: 14px 16px; margin: 0; border-top: 1px solid var(--kx-line); padding-block: 16px; }
dt { color: var(--kx-sub); }
dd { white-space: pre-line; }
table { width: 100%; border-collapse: separate; border-spacing: 0; table-layout: fixed; overflow: hidden; }
th, td { text-align: left; vertical-align: middle; padding: 10px 12px; }
th { font-weight: 500; background: var(--kx-bg); padding-block: 8px; }
th:first-child { width: 34%; }
th:nth-child(2) { width: 26%; }
th:nth-child(3) { width: 20%; }
.grants th:nth-child(3) { width: 16%; }
th, tr:not(:last-child) td { border-bottom: 1px solid var(--kx-line); }
td button { display: inline-flex; vertical-align: middle; font-size: var(--app-text-base); max-width: 100%; }
td[colspan] button { margin-left: 12px; font-size: var(--app-text-sm); }
td :deep(.access-level) { height: 22px; border-radius: var(--app-radius-xs); font-size: var(--app-text-xs); line-height: 18px; }
.no-scope { display: grid; justify-items: center; align-content: center; min-height: 340px; gap: 8px; text-align: center; }
.no-scope .t-button {
  padding-inline: 12px;
  border: 1px solid var(--kx-ink);
  border-radius: var(--app-radius-lg);
  font-weight: 500;
}
.no-scope > .kxz-icon { padding: 11px; box-sizing: content-box; color: var(--kx-jade); background: var(--kx-bg); border-radius: var(--app-radius-xl); }
.no-scope strong { font: 600 16px/24px var(--kx-font); margin-bottom: 8px; }
@media (max-width: 1024px) {
  .group-title { flex-direction: column; align-items: flex-start; gap: 4px; }
  .group-title p { max-width: none; }
  table, tbody { display: block; }
  thead { display: none; }
  tr { display: grid; padding: 12px; gap: 8px; }
  tr + tr { border-top: 1px solid var(--kx-line); }
  tr:not(:last-child) td { border-bottom: none; }
  td { padding: 0; }
  td[data-label] { display: grid; grid-template-columns: 72px minmax(0,1fr); gap: 8px; align-items: baseline; justify-items: start; }
  td[data-label]::before { content: attr(data-label); color: var(--kx-note); }
  .vacant tr { padding: 0; }
}
@media (max-width: 720px) {
  .group-title { gap: 2px; }
  .queue, .empty { flex-wrap: wrap; gap: 8px; }
  .queue button { width: 100%; justify-content: center; }
  button, .refresh, .queue button { min-height: 44px; }
  time { float: none; display: block; }
  dl { grid-template-columns: minmax(0, 1fr); gap: 4px; }
}
</style>
