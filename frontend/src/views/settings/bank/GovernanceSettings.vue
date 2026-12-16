<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { bankSpace, atLeast, type DocumentTasks, type Grant, type LibrarySummary, type Space } from '@/api/bankSpace'
import { listKnowledgeFiles } from '@/api/knowledge-base'
import { useUIStore } from '@/stores/ui'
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
      <t-button v-if="historyVisible" size="small" variant="outline" :loading="historyLoading" @click="historyRefresh++">刷新记录</t-button>
      <t-button v-else size="small" variant="outline" :loading="busy" @click="load">刷新队列</t-button>
    </header>
    <div class="switcher" role="group" aria-label="治理视图">
      <button :aria-pressed="!historyVisible" @click="historyVisible = false">复核与筛查</button>
      <button :aria-pressed="historyVisible" @click="historyVisible = true">问答审计</button>
    </div>
    <template v-if="historyVisible">
      <p v-if="answerHistory.length">显示本人最近 20 次提问中仍可查看的记录。来源权限或版本变更后，相关记录可能隐藏。</p>
      <p v-if="historyLoading" role="status">正在核对来源权限…</p>
      <p v-else-if="historyFailed" role="alert">问答记录暂时不可用，请刷新重试。</p>
      <div v-else-if="!answerHistory.length" class="no-scope">
        <KxzIcon name="history" size="32px" aria-hidden="true" />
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
      <KxzIcon name="task-checked" size="32px" aria-hidden="true" />
      <strong>暂无可治理的知识库</strong>
      <t-button theme="primary" @click="openSpace">查看知识库</t-button>
    </div>
    <template v-else>
      <p v-if="busy" role="status">正在核对可管理的授权和文档…</p>
      <p v-else>当前账号可编辑 {{ inspected }} 个知识库。仅检查可管理的授权和可编辑库中的文档。</p>
      <p v-if="failures" class="warning" role="alert">有 {{ failures }} 项数据未能读取，筛查结果可能不完整。请刷新重试。</p>
      <h3>入库复核队列</h3>
      <div v-if="queueFailed" class="empty" role="alert">待办读取失败 <button @click="load">重试</button></div>
      <div v-else-if="!queue.length && !busy" class="empty"><KxzIcon name="task-checked" /> 当前没有需要你复核的文档。<button @click="openSpace">查看知识库</button></div>
      <div v-for="item in queue" :key="item.kb_id" class="queue">
        <strong>{{ item.name }}</strong><StatusBadge label="待复核" /><span>{{ item.review }} 篇</span>
        <button @click="openLibrary(item.kb_id, {tab:'management',docFilter:'review'})">进入复核</button>
      </div>
      <div v-if="busy" class="app-skeleton" />
      <template v-else>
        <h3>权限过宽的知识库</h3>
        <p>按广场权限上限与部门默认权限筛查。部门授权高于默认值时，需人工核对。</p>
        <table aria-label="权限过宽的知识库">
          <thead v-if="grants.length"><tr><th>知识库</th><th>授权对象</th><th>当前权限</th><th>核对原因</th></tr></thead>
          <tbody>
            <tr v-for="row in grants" :key="row.grant.id">
              <td><button @click="openLibrary(row.kb.kb_id, {tab:'access'})">{{ row.kb.name }}</button></td>
              <td>{{ row.grant.subject.name }}</td><td><AccessLevelTag :level="row.grant.level" exact /></td><td>{{ row.reason }}</td>
            </tr>
            <tr v-if="!grants.length"><td colspan="4">已读取的授权中暂无匹配项。<button @click="openSpace">查看共享状态</button></td></tr>
          </tbody>
        </table>
        <template v-for="group in [{title:'长期未复核文档', rows:stale}, {title:'无责任人文档', rows:unassigned}]" :key="group.title">
          <h3>{{ group.title }}</h3>
          <p v-if="group.rows === stale">仅检查开启复核提醒的知识库。按各库周期计算，超过下次复核日才标记。{{ undated ? `${undated} 篇缺少日期，未纳入判断。` : '' }}</p>
          <p v-else>仅列出开启提醒且文档与知识库均未指定责任人的条目。</p>
          <table :aria-label="group.title">
            <thead v-if="group.rows.length"><tr><th>文档</th><th>所属知识库</th><th>上次复核</th><th>下次复核</th></tr></thead>
            <tbody>
              <tr v-for="row in group.rows" :key="row.file.id">
                <td><button @click="openLibrary(row.kb.kb_id, {knowledge_id:row.file.id})">{{ row.file.title || row.file.file_name || '未命名文档' }}</button></td>
                <td>{{ row.kb.name }}</td><td>{{ row.dates.last || '—' }}</td><td>{{ row.dates.next || '—' }}</td>
              </tr>
              <tr v-if="!group.rows.length"><td colspan="4">已读取的文档中暂无匹配项。<button @click="openSpace">查看知识库</button></td></tr>
            </tbody>
          </table>
        </template>
      </template>
    </template>
  </section>
</template>

<style scoped>
@media print{.record.restricted{display:none}}
.governance{font-size:var(--app-text-base);line-height:1.65;color:var(--app-ink);overflow-wrap:anywhere}
header,.queue,.switcher,.empty{display:flex;align-items:center;flex-wrap:wrap;gap:var(--app-space-2)}
header{justify-content:space-between}
h2,h3,strong{font-weight:600;margin:0}
h2{font-size:var(--app-page-title)}
h3{font-size:var(--app-text-lg);margin:var(--app-space-5) 0 var(--app-space-2)}
.governance p,.empty,.queue,time,table{font-size:var(--app-text-sm);color:var(--app-ink-2)}
.governance p{margin:var(--app-space-1) 0 var(--app-space-2)}
.governance .warning{color:var(--app-status-pending)}
.switcher{margin:var(--app-space-3) 0;border-bottom:1px solid var(--app-line)}
button:not(.t-button){border:none;background:none;font:inherit;padding:0;color:var(--app-ink);text-decoration:underline;text-underline-offset:3px;cursor:pointer;text-align:left;overflow-wrap:anywhere}
.switcher button{padding:var(--app-space-2);text-decoration:none;border-bottom:2px solid transparent;color:var(--app-ink-2)}
.switcher button[aria-pressed=true]{border-color:var(--app-ink);color:var(--app-ink);font-weight:600}
.empty,.queue,.record{padding-block:var(--app-space-2);border-bottom:1px solid var(--app-line)}
.queue button,.empty button{margin-left:auto}
.record{position:relative}
summary{cursor:pointer;font-weight:500}
time{float:right}
dl{display:grid;grid-template-columns:auto minmax(0,1fr);gap:var(--app-space-2);font-size:var(--app-text-sm)}
dt{color:var(--app-ink-2)}
dd{margin:0;white-space:pre-line}
table{width:100%;border-collapse:collapse;table-layout:fixed}
th,td{padding:6px var(--app-space-2);text-align:left;border-bottom:1px solid var(--app-line)}
th{background:var(--app-surface);font-weight:500}
td[colspan] button{margin-left:var(--app-space-3)}
.app-skeleton{height:84px}
@media(max-width:560px){th,td{padding-inline:2px}time{display:block;float:none}}

.switcher { margin: 16px 0; gap: 16px; }
.switcher button { min-height: 40px; padding: 0 4px; }
.governance button:focus-visible, .governance summary:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.governance table { background: var(--app-surface); }
.governance table th { background: var(--app-sidebar); }
.governance th, .governance td { min-height: 36px; padding: 8px; }
.queue, .record { padding-block: 12px; }
.empty { padding-block: 8px; }
.no-scope { display: grid; justify-items: center; gap: var(--app-space-4); padding-block: 52px; text-align: center; color: var(--app-ink-2); }
.no-scope strong { color: var(--app-ink); font-size: var(--app-text-lg); font-weight: 500; }
</style>
