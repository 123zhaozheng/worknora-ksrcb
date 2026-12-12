<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { atLeast, type LibrarySummary } from '@/api/bankSpace'
import { get, post } from '@/utils/request'
import { bankDate, documentStatus } from '@/views/knowledge/documentPolicy'
import { highestClassification } from '@/components/bank/classification'
import { reviewDates } from '@/components/bank/reviewDates'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import ClassificationBadge from '@/components/bank/ClassificationBadge.vue'
import { readerSource } from '@/components/bank/readerSource'
import { sourceSentence, type Citation, type Passage, type SourceDocument } from './evidence'
import { answerHistory, recordAnswer, type RetrievedFile } from './answerHistory'
import type { Hit } from './useKnowledgeSearch'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'

const props = defineProps<{ query: string; libraries: LibrarySummary[]; files: Hit[]; loading: boolean; unavailable: boolean }>()
const emit = defineEmits<{ navigate: []; reset: [] }>()
const router = useRouter()
const citations = shallowRef<Citation[]>([])
const pending = ref(false)
const incomplete = ref(false)
const progress = ref('')
const active = ref<number>()
const recordId = ref<number>()
const record = computed(() => answerHistory.value.find(item => item.id === recordId.value))
const feedbackChoices = ['有帮助', '需改进'] as const
const overall = computed(() => highestClassification(citations.value.map(item => item.document)))
const warning = computed(() => citations.value.some(({ document }) => {
  const { next } = reviewDates(document.custom_metadata ?? {})
  return ['待复核', '已失效'].includes(documentStatus(document)) ||
    (document.valid_through && document.valid_through < bankDate()) || (next && next < bankDate())
}))

async function collect(signal: AbortSignal) {
  const query = props.query
  const queue = props.libraries.filter(kb => kb.document_count > 0 && kb.type === 'document' && atLeast(kb.my_level, 'read'))
  const sources = new Map<string, Citation>()
  const retrieved: RetrievedFile[] = props.files.flatMap(hit => hit.documentId
    ? [{ id: hit.documentId, title: hit.title, library: hit.kb.name }] : [])
  let failures = false
  while (queue.length && !signal.aborted && sources.size < 3) {
    const batch = queue.splice(0, 3)
    progress.value = batch.map(item => item.name).join('、')
    const results = await Promise.allSettled(batch.map(async kb => {
      const result = await post<{ success: boolean; data: Passage[] }>(
        `/api/v1/knowledge-bases/${encodeURIComponent(kb.kb_id)}/hybrid-search`,
        { query_text: query, match_count: 3 }, { signal },
      )
      if (!result.success) throw new Error('检索未完成')
      return { kb, passages: result.data || [] }
    }))
    for (const result of results) {
      if (signal.aborted) return
      if (result.status === 'rejected') { failures = true; continue }
      const { kb, passages } = result.value
      for (const passage of passages) {
        if (passage.knowledge_id) retrieved.push({
          id: passage.knowledge_id, title: passage.knowledge_title || passage.knowledge_id, library: kb.name,
        })
      }
      for (const passage of passages) {
        if (sources.size >= 3 || signal.aborted) break
        if (!passage.knowledge_id || sources.has(passage.knowledge_id) || !passage.content) continue
        const sentence = sourceSentence(passage.content, query)
        if (!sentence) continue
        try {
          const detail = await get<{ success: boolean; data: SourceDocument }>(
            `/api/v1/knowledge/${encodeURIComponent(passage.knowledge_id)}`, { signal },
          )
          const document = detail.data
          if (!detail.success || document?.id !== passage.knowledge_id || document.knowledge_base_id !== kb.kb_id) continue
          sources.set(document.id, { kb, document, passage, sentence })
        } catch { failures = true }
      }
    }
  }
  if (signal.aborted) return
  citations.value = [...sources.values()]
  recordId.value = recordAnswer(query, retrieved, citations.value)
  incomplete.value = failures
  pending.value = false
}
watch(() => [props.query, props.libraries, props.loading], (_, __, cleanup) => {
  active.value = undefined
  recordId.value = undefined
  citations.value = []
  incomplete.value = false
  progress.value = ''
  pending.value = props.loading
  if (props.loading || !props.query) return
  pending.value = true
  const controller = new AbortController()
  const timer = setTimeout(() => void collect(controller.signal), 240)
  cleanup(() => { clearTimeout(timer); controller.abort() })
}, { immediate: true })

async function openSource(item: Citation) {
  readerSource.value = { id: item.document.id, sentence: item.sentence, chunkIndex: item.passage.chunk_index || 0 }
  const failure = await router.push({ name: 'knowledgeBaseDetail', params: { kbId: item.kb.kb_id }, query: { knowledge_id: item.document.id } })
  if (failure) readerSource.value = undefined
  else emit('navigate')
}
</script>

<template>
  <section class="answer" aria-label="AI 答案" aria-live="polite">
    <header>
      <strong>AI 答案</strong>
      <span v-if="pending">正在检索{{ progress ? `：${progress}…` : '有权限的知识库…' }}</span>
      <template v-else-if="citations.length">
        <span>基于你有权限的 {{ citations.length }} 篇文档 · 原文摘录</span>
        <span v-if="overall" class="overall">密级 <ClassificationBadge :source="{ classification: overall }" /></span>
        <StatusBadge v-else class="overall" label="密级未标全" />
      </template>
      <span v-else>未找到可引用的原文，暂不生成答案。</span>
    </header>
    <p v-if="warning" class="warning">引用包含已过期或待复核文档，请核对现行版本。</p>
    <p v-if="!pending && (incomplete || unavailable)" class="warning">部分来源暂时不可用，结果可能不完整。</p>
    <div v-for="(item, index) in citations" :key="item.document.id" class="claim">
      {{ item.sentence }}
      <button class="reference" :aria-label="`引用 ${index + 1}，查看原文`" :aria-expanded="active === index"
        @mouseenter="active = index" @focus="active = index" @click="openSource(item)">{{ index + 1 }}</button>
      <div v-if="active === index" class="source">
        <button class="source-title" @click="openSource(item)">{{ item.document.title || item.document.file_name }} <t-icon name="arrow-right" /></button>
        <div>{{ item.document.custom_metadata?.responsible_department || item.document.custom_metadata?.['责任部门'] || item.kb.owner.department_name || '部门未标注' }} · {{ item.document.updated_at?.slice(0,10) || '更新时间未标注' }} · 密级 <ClassificationBadge :source="item.document" /></div>
        <blockquote>{{ item.passage.content.slice(0, 360).replace(/^#{1,6}\s+/gm, '') }}</blockquote>
      </div>
    </div>
    <button v-if="!pending && !citations.length" class="reset" @click="emit('reset')">换个关键词</button>
    <div v-if="record && citations.length" class="feedback" role="group" aria-label="回答反馈">
      <button v-for="choice in feedbackChoices" :key="choice" :aria-pressed="record.feedback === choice"
        @click="record.feedback = choice">{{ choice }}</button>
      <span v-if="record.feedback" role="status">已记入本次会话</span>
    </div>
    <PreviewWatermark v-if="record?.watermarked" />
  </section>
</template>

<style scoped>
.answer{margin:var(--app-space-1);padding:var(--app-space-3) var(--app-space-4);background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg);font-size:var(--app-text-base);line-height:1.7;overflow-wrap:anywhere}
header{display:flex;align-items:center;gap:var(--app-space-2);flex-wrap:wrap;color:var(--app-ink-2);font-size:var(--app-text-sm)}
strong{font-size:var(--app-text-base);color:var(--app-ink);font-weight:600}
.overall{margin-left:auto}
.claim,.warning{margin:var(--app-space-2) 0 0}
.warning{color:var(--app-status-pending);font-size:var(--app-text-sm)}
button{font:inherit;cursor:pointer;color:inherit;border:0;background:none;padding:0}
.reference{min-width:24px;min-height:22px;margin-left:var(--app-space-1);font-size:var(--app-text-sm);border-radius:var(--app-radius-pill);background:var(--app-selected)}
.source{margin-block:var(--app-space-2);padding:var(--app-space-2) var(--app-space-3);border-left:2px solid var(--app-line-strong);font-size:var(--app-text-sm);background:var(--app-bg);color:var(--app-ink-2)}
.source-title,.reset{font-weight:500;color:var(--app-ink);text-decoration:underline;text-underline-offset:3px}
.reset{font-size:var(--app-text-sm);margin-top:var(--app-space-1)}
blockquote{margin:var(--app-space-1) 0 0}
.answer{position:relative}
.feedback{display:flex;align-items:center;gap:var(--app-space-2);margin-top:var(--app-space-2);font-size:var(--app-text-sm);color:var(--app-ink-2)}
.feedback button{border:1px solid var(--app-line-strong);border-radius:var(--app-radius-md);padding:2px var(--app-space-2)}
.feedback button:hover,.feedback button[aria-pressed=true]{background:var(--app-selected);color:var(--app-ink)}
</style>
