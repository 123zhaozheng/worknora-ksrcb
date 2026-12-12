<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef } from 'vue'
import { useRouter } from 'vue-router'
import { bankSpace, atLeast, type DocumentTasks, type Grant, type LibrarySummary, type Space } from '@/api/bankSpace'
import { listKnowledgeFiles } from '@/api/knowledge-base'
import { useUIStore } from '@/stores/ui'
import AccessLevelTag from '@/components/bank/AccessLevelTag.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'
import { bankDate } from '@/views/knowledge/documentPolicy'
import { visibleLibrary } from '@/views/spaces/libraryDisplay'
import { answerHistory } from '@/views/home/answerHistory'
import type { SourceDocument } from '@/views/home/evidence'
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
const historyVisible = ref(false)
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
  const today = bankDate()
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
      if (kb.type !== 'document' || !kb.document_count) continue
      try {
        let count = 0
        for (let page = 1; !signal.aborted; page++) {
          const result = await listKnowledgeFiles(kb.kb_id, { page, page_size: 100 }, { signal })
          if (!result.success || !Array.isArray(result.data)) throw new Error('文档列表不可用')
          for (const file of result.data as SourceDocument[]) {
            if (file.document_state === 'withdrawn' || (file.replaced_on && file.replaced_on <= today)) continue
            documents.push({ kb, file, dates: documentConcerns(file, today) })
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
      <t-button size="small" variant="outline" :loading="busy" @click="load">刷新队列</t-button>
    </header>
    <div class="switcher" role="group" aria-label="治理视图">
      <button :aria-pressed="!historyVisible" @click="historyVisible = false">复核与筛查</button>
      <button :aria-pressed="historyVisible" @click="historyVisible = true">问答审计</button>
    </div>
    <template v-if="historyVisible">
      <p>仅保留当前账号在本标签页最近 50 条问答。刷新、退出或切换账号后清空，尚未接入服务端审计。</p>
      <div v-if="!answerHistory.length" class="empty">
        <t-icon name="history" /> 本次会话暂无问答记录。
        <button @click="ui.closeSettings(); router.push({name:'home'})">前往提问</button>
      </div>
      <details v-for="entry in answerHistory" :key="entry.id" class="record">
        <summary>{{ entry.question }} <time>{{ entry.time }}</time></summary>
        <dl>
          <dt>检索文档</dt><dd><div v-for="doc in entry.documents" :key="doc.id">{{ doc.title }} · {{ doc.library }}</div><span v-if="!entry.documents.length">未命中</span></dd>
          <dt>答案</dt><dd>{{ entry.answer || '未生成有依据的答案' }}</dd>
          <dt>引用</dt><dd><div v-for="(source, index) in entry.citations" :key="source.documentId">[{{ index + 1 }}] {{ source.file }} <code>{{ source.chunk }}</code></div><span v-if="!entry.citations.length">无</span></dd>
          <dt>用户反馈</dt><dd>{{ entry.feedback || '未反馈' }}</dd>
        </dl>
        <PreviewWatermark v-if="entry.watermarked" />
      </details>
    </template>
    <template v-else>
      <p v-if="busy" role="status">正在核对可管理的授权和文档…</p>
      <p v-else>当前账号可编辑 {{ inspected }} 个知识库。仅检查可管理的授权和可编辑库中的文档。</p>
      <p v-if="failures" class="warning" role="alert">有 {{ failures }} 项数据未能读取，筛查结果可能不完整。请刷新重试。</p>
      <h3>待复核队列</h3>
      <div v-if="queueFailed" class="empty" role="alert">待办读取失败 <button @click="load">重试</button></div>
      <div v-else-if="!queue.length && !busy" class="empty"><t-icon name="task-checked" /> 当前没有需要你复核的文档。<button @click="openSpace">查看知识库</button></div>
      <div v-for="item in queue" :key="item.kb_id" class="queue">
        <strong>{{ item.name }}</strong><StatusBadge label="待复核" /><span>{{ item.review }} 篇</span>
        <button @click="openLibrary(item.kb_id, {tab:'management',docFilter:'review'})">进入复核</button>
      </div>
      <div v-if="busy" class="app-skeleton" />
      <template v-else>
        <h3>权限过宽的知识库</h3>
        <p>按广场权限上限与部门默认权限筛查。部门授权高于默认值时，需人工核对。</p>
        <table aria-label="权限过宽的知识库">
          <thead><tr><th>知识库</th><th>授权对象</th><th>当前权限</th><th>核对原因</th></tr></thead>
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
          <p v-if="group.rows === stale">已过下次复核日，或未约定日期且距上次复核超过 365 天。{{ undated ? `${undated} 篇缺少日期，未纳入判断。` : '' }}</p>
          <p v-else>列出文档元数据中未登记责任人的条目，打开文档核对属性。</p>
          <table :aria-label="group.title">
            <thead><tr><th>文档</th><th>所属知识库</th><th>上次复核</th><th>下次复核</th></tr></thead>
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
.governance{font-size:var(--app-text-base);line-height:1.65;color:var(--app-ink);overflow-wrap:anywhere}
header,.queue,.switcher,.empty{display:flex;align-items:center;flex-wrap:wrap;gap:var(--app-space-2)}
header{justify-content:space-between}
h2,h3,strong{font-weight:600;margin:0}
h2{font-size:var(--app-page-title)}
h3{font-size:var(--app-text-base);margin:var(--app-space-4) 0 var(--app-space-1)}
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
</style>
