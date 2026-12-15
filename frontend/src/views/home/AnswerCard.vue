<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { bankSpace, type Answer, type Feedback } from '@/api/bankSpace'
import AnswerSource from '@/components/bank/AnswerSource.vue'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import { citedSentences, missingParts, rankingNotice } from './evidence'
import type { Scope } from './useKnowledgeSearch'

const props = defineProps<{ query: string; scope: Scope; submission: number }>()
const emit = defineEmits<{ navigate: []; reset: []; retry: [] }>()
const answer = ref<Answer>()
const pending = ref(false)
const saving = ref(false)
const feedbackFailed = ref(false)
const choices: Feedback[] = ['有帮助', '需改进']
const citations = computed(() => citedSentences(answer.value))
const sourceCount = computed(() => new Set(citations.value.map(item => item.document.id)).size)

watch(() => [props.query, props.scope, props.submission], async (_, __, cleanup) => {
  const controller = new AbortController()
  cleanup(() => controller.abort())
  answer.value = undefined
  saving.value = feedbackFailed.value = false
  pending.value = true
  try {
    const result = await bankSpace.ask(props.query, props.scope, controller.signal)
    if (!controller.signal.aborted) answer.value = result
  } catch {
    if (!controller.signal.aborted) answer.value = undefined
  } finally {
    if (!controller.signal.aborted) pending.value = false
  }
}, { immediate: true })

async function feedback(choice: Feedback) {
  const record = answer.value
  if (!record || saving.value || record.feedback === choice) return
  saving.value = true
  feedbackFailed.value = false
  try {
    const result = await bankSpace.feedback(record.id, choice)
    if (record === answer.value) record.feedback = result.value
  } catch {
    if (record === answer.value) feedbackFailed.value = true
  } finally {
    if (record === answer.value) saving.value = false
  }
}

</script>

<template>
  <section class="answer" :class="{ restricted: answer?.print_restricted }"
    :aria-label="answer?.generated_answer ? 'AI 归纳与原文摘答' : '原文摘答'" aria-live="polite">
    <div v-if="answer?.generated_answer" class="generated-answer" aria-label="AI 归纳">
      <header>
        <strong>AI 归纳</strong>
        <span>由全行默认模型根据下方原文引用生成，请核对原文。</span>
      </header>
      <p class="generated-text">{{ answer.generated_answer }}</p>
    </div>
    <header>
      <strong>原文摘答</strong>
      <span v-if="pending">正在检索当前范围内有权限的文档，核对原文和版本…</span>
      <template v-else-if="!answer || answer.outcome === 'unavailable'">
        <span>检索未完成，暂时无法判断是否有依据。</span><button class="link" @click="emit('retry')">重试</button>
      </template>
      <span v-else-if="citations.length">基于你有权限的 {{ sourceCount }} 篇文档</span>
      <span v-else-if="answer.outcome === 'related'">找到相关文档，原文依据不足。请补充产品、版本或期限。</span>
      <span v-else>在你有权限的范围内未找到依据。</span>
      <StatusBadge v-if="answer?.classification" :label="answer.classification" title="已启用密级的引用中最高级别" />
      <StatusBadge v-else-if="answer?.unclassified" label="未标注" />
    </header>
    <p v-if="answer?.mixed || answer?.unclassified || citations.some(item => item.document.overdue)" class="warning">
      <span v-if="answer?.mixed">密级仅覆盖已开启管理的来源。</span>
      <span v-if="answer?.unclassified">有引用尚未标注密级。</span>
      <span v-if="citations.some(item => item.document.overdue)">引用中有周期复核逾期的文档，请核对原文。</span>
    </p>
    <p v-if="answer?.partial && answer.outcome !== 'unavailable'" class="warning">部分来源未完成检索，结果可能不完整。</p>
    <p v-if="rankingNotice(answer)" :class="answer?.degraded ? 'warning' : 'notice'">{{ rankingNotice(answer) }}</p>
    <p v-if="answer?.rerank_model?.name && answer.rerank_outcome !== 'no_candidates'" class="notice rank">
      <span>{{ answer.rerank_outcome === 'ok' ? '本次重排' : '重排配置' }}</span>
      <span>{{ answer.rerank_model.name }}</span>
      <span>{{ answer.rerank_model.source === 'tenant' ? '工作区指定' : answer.rerank_model.source === 'bank' ? '全行默认' : '自动选择' }}</span>
      <span v-if="answer.retrieval" title="每个模型组、每个检索词的正文返回上限">Top K {{ answer.retrieval.top_k }}</span>
    </p>
    <p v-if="missingParts(answer)" class="notice">{{ missingParts(answer) }}缺少明确依据，仅列出已核实的原文。</p>
    <div v-for="({ document: doc, citation }, index) in citations" :key="`${citation.chunk_id}:${citation.start}`" class="claim">
      <span class="quotation">{{ citation.sentence }}</span>
      <AnswerSource :doc="doc" :citation="citation" :number="index + 1" @navigate="emit('navigate')" />
    </div>
    <template v-if="answer?.outcome === 'related'">
      <AnswerSource v-for="doc in answer.documents" :key="doc.id" :doc="doc" @navigate="emit('navigate')" />
    </template>
    <button v-if="answer?.outcome === 'none'" class="link" @click="emit('reset')">换个关键词</button>
    <div v-if="answer && citations.length" class="feedback" role="group" aria-label="回答反馈">
      <button v-for="choice in choices" :key="choice" :aria-pressed="answer.feedback === choice" :disabled="saving"
        @click="feedback(choice)">{{ choice }}</button>
      <span v-if="feedbackFailed" role="alert">反馈未保存，请重试</span>
      <span v-else-if="answer.feedback" role="status">反馈已保存</span>
    </div>
    <PreviewWatermark v-if="answer?.watermarked" />
  </section>
</template>

<style scoped>
@media print{.answer.restricted{display:none}}
.answer{position:relative;margin:var(--app-space-1);padding:var(--app-space-3) var(--app-space-4);background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg);font-size:var(--app-text-base);line-height:1.7;overflow-wrap:anywhere}
header,.feedback{display:flex;align-items:center;gap:var(--app-space-2);flex-wrap:wrap;color:var(--app-ink-2);font-size:var(--app-text-sm)}
strong{font-size:var(--app-text-base);color:var(--app-ink);font-weight:600}
.generated-answer{margin-bottom:var(--app-space-3);padding-bottom:var(--app-space-3);border-bottom:1px solid var(--app-line)}
.generated-text{margin:var(--app-space-2) 0 0;color:var(--app-ink);white-space:pre-wrap}
.claim,.warning,.feedback{margin:var(--app-space-2) 0 0}
.warning{color:var(--app-status-pending);font-size:var(--app-text-sm)}
.notice{color:var(--app-ink-2);font-size:var(--app-text-sm);margin:var(--app-space-2) 0 0}
.rank{display:flex;flex-wrap:wrap;gap:var(--app-space-2)}
.rank span:nth-child(2){font-weight:500;color:var(--app-ink)}
.quotation{white-space:pre-wrap}
button{font:inherit;cursor:pointer;color:inherit;border:0;background:none;padding:0}
.link{font-weight:500;color:var(--app-ink);text-decoration:underline;text-underline-offset:3px}
.feedback button{border:1px solid var(--app-line-strong);border-radius:var(--app-radius-md);padding:2px var(--app-space-2)}
.feedback button:hover,.feedback button[aria-pressed=true]{background:var(--app-selected);color:var(--app-ink)}
</style>
