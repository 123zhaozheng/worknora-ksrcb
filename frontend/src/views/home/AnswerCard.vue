<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { bankSpace, type Answer, type AnswerStreamEvent, type Feedback } from '@/api/bankSpace'
import AnswerSource from '@/components/bank/AnswerSource.vue'
import PreviewWatermark from '@/components/bank/PreviewWatermark.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import {
  answerGovernance, applyAnswerGovernance, citedSentences, missingParts, rankingNotice,
  type AnswerGovernance,
} from './evidence'
import type { Scope } from './useKnowledgeSearch'

const props = defineProps<{ query: string; scope: Scope; submission: number; sessionId?: string }>()
const emit = defineEmits<{ navigate: []; reset: []; retry: [] }>()
const answer = ref<Answer>()
const pending = ref(false)
const saving = ref(false)
const feedbackFailed = ref(false)
const progressMessage = ref('')
const failureMessage = ref('')
const stopped = ref(false)
const choices: Feedback[] = ['有帮助', '需改进']
const citations = computed(() => citedSentences(answer.value))
const sourceCount = computed(() => new Set(citations.value.map(item => item.document.id)).size)
const stopMessage = computed(() => answer.value ? '已停止生成，以上为已核准的部分内容。' : '已停止生成。')
const canFeedback = computed(() => Boolean(
  answer.value?.id && !pending.value && !failureMessage.value && !stopped.value && citations.value.length,
))

function newUuid() {
  const cryptoApi = globalThis.crypto
  if (cryptoApi && typeof cryptoApi.randomUUID === 'function') return cryptoApi.randomUUID()
  const bytes = new Uint8Array(16)
  if (cryptoApi?.getRandomValues) cryptoApi.getRandomValues(bytes)
  else for (let index = 0; index < bytes.length; index++) bytes[index] = Math.floor(Math.random() * 256)
  bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

let sessionId = props.sessionId || newUuid()
let activeScope = props.scope
let requestId = ''
let controller: AbortController | undefined
let version = 0
let lastSeq = 0
let restartNeeded = false
let governance: AnswerGovernance = {}
let governanceReady = false

function resetAnswer() {
  answer.value = undefined
  saving.value = feedbackFailed.value = false
  progressMessage.value = ''
  failureMessage.value = ''
  stopped.value = false
  governance = {}
  governanceReady = false
  lastSeq = 0
  restartNeeded = false
}

function errorMessage(error: unknown) {
  if (error && typeof error === 'object' && 'message' in error) {
    const message = (error as { message?: unknown }).message
    if (typeof message === 'string' && message.trim()) return message
  }
  return '回答生成中断，请重试。'
}

function applySnapshot(snapshot: Answer) {
  const merged = applyAnswerGovernance(snapshot, governance)
  const previous = answer.value
  if (previous?.id && previous.id === merged.id && previous.feedback) merged.feedback = previous.feedback
  answer.value = merged
}

function handleEvent(event: AnswerStreamEvent) {
  if (event.kind === 'interrupted' || event.kind === 'error') restartNeeded = true
  if (event.seq <= lastSeq) {
    if (event.kind === 'interrupted' || event.kind === 'error') {
      failureMessage.value = event.message || (event.kind === 'interrupted' ? '回答生成已中断，请重试。' : '回答生成失败，请重试。')
    }
    return
  }
  if (event.seq !== lastSeq + 1) throw new Error('回答流序号不连续，请重试。')
  switch (event.kind) {
    case 'progress':
      if (event.message) progressMessage.value = event.message
      break
    case 'governance':
      if (!event.answer) throw new Error('回答治理信息缺失，已停止展示。')
      governance = answerGovernance(event.answer)
      governanceReady = true
      break
    case 'segment':
      if (!governanceReady) throw new Error('回答尚未完成输出治理，已停止展示。')
      if (!event.answer) throw new Error('回答片段缺少内容，请重试。')
      applySnapshot(event.answer)
      break
    case 'final':
      if (!governanceReady) throw new Error('回答尚未完成输出治理，已停止展示。')
      if (!event.answer) throw new Error('回答最终结果缺失，请重试。')
      applySnapshot(event.answer)
      pending.value = false
      break
    case 'interrupted':
    case 'error':
      failureMessage.value = event.message || (event.kind === 'interrupted' ? '回答生成已中断，请重试。' : '回答生成失败，请重试。')
      break
  }
  lastSeq = event.seq
}

async function runStream(target: AbortController, runVersion: number, retry: boolean) {
  failureMessage.value = ''
  progressMessage.value = ''
  if (retry) stopped.value = false
  pending.value = true
  try {
    await bankSpace.askStream({
      query: props.query,
      scope: props.scope,
      request_id: requestId,
      session_id: sessionId,
    }, {
      signal: target.signal,
      onEvent: event => {
        if (!target.signal.aborted && controller === target && runVersion === version) handleEvent(event)
      },
    })
  } catch (error) {
    if (target.signal.aborted || controller !== target || runVersion !== version) return
    if (error && typeof error === 'object' && 'status' in error && error.status === 409) restartNeeded = true
    failureMessage.value = errorMessage(error)
  } finally {
    if (!target.signal.aborted && controller === target && runVersion === version) {
      pending.value = false
      controller = undefined
    }
  }
}

watch([() => props.query, () => props.scope, () => props.submission], (_, __, cleanup) => {
  if (props.scope !== activeScope) {
    activeScope = props.scope
    sessionId = props.sessionId || newUuid()
  }
  resetAnswer()
  requestId = newUuid()
  const target = new AbortController()
  controller = target
  const runVersion = ++version
  cleanup(() => {
    if (controller === target) controller = undefined
    target.abort()
  })
  void runStream(target, runVersion, false)
}, { immediate: true })

function stop() {
  if (!pending.value) return
  version++
  controller?.abort()
  controller = undefined
  pending.value = false
  failureMessage.value = ''
  restartNeeded = true
  stopped.value = true
}

function retryStream() {
  if (pending.value || !requestId) return
  controller?.abort()
  // A dropped connection can replay an audited result. A terminal cancellation
  // must start a new request and receive a fresh governance event.
  if (restartNeeded) {
    resetAnswer()
    requestId = newUuid()
  }
  const target = new AbortController()
  controller = target
  const runVersion = ++version
  void runStream(target, runVersion, true)
}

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

onBeforeUnmount(() => {
  version++
  controller?.abort()
  controller = undefined
  sessionId = ''
})

</script>

<template>
  <section class="answer" :class="{ restricted: answer?.print_restricted }"
    :aria-label="answer?.generated_answer ? 'AI 归纳与原文摘答' : '原文摘答'" :aria-busy="pending" aria-live="polite">
    <div v-if="answer?.generated_answer" class="generated-answer" aria-label="AI 归纳">
      <details class="model-note">
        <summary><strong>AI 归纳</strong> · 请核对原文</summary>
        由全行默认模型根据下方原文引用生成。
      </details>
      <p class="generated-text">{{ answer.generated_answer }}</p>
    </div>
    <header>
      <strong :class="{ 'print-or-reader': answer?.generated_answer }">原文摘答</strong>
      <span v-if="pending">{{ progressMessage || (answer ? '正在继续生成并核对引用…' : '正在检索当前范围内有权限的文档，核对原文和版本…') }}</span>
      <button v-if="pending" type="button" class="link" @click="stop">停止生成</button>
      <template v-else-if="failureMessage || stopped">
        <span role="alert">{{ failureMessage || stopMessage }}</span>
        <button type="button" class="link" @click="retryStream">重试</button>
      </template>
      <template v-else-if="!answer || answer.outcome === 'unavailable'">
        <span>检索未完成，暂时无法判断是否有依据。</span>
        <button type="button" class="link" @click="emit('retry')">重试</button>
      </template>
      <span v-else-if="citations.length">基于权限范围内的 {{ sourceCount }} 篇文档</span>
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
    <p v-if="missingParts(answer)" class="notice">{{ missingParts(answer) }}缺少明确依据，仅列出已核实的原文。</p>
    <div v-for="({ document: doc, citation }, index) in citations" :key="`${citation.chunk_id}:${citation.start}`" class="claim">
      <span class="quotation" :class="{ 'print-or-reader': answer?.generated_answer }">{{ citation.sentence }}</span>
      <AnswerSource :doc="doc" :citation="citation" :number="index + 1" @navigate="emit('navigate')">
        <template #reference="{ readable }">
          <span class="source-number">来源 {{ index + 1 }}</span>
          <span class="source-name">{{ doc.title }}</span>
          <span v-if="readable">片段 {{ citation.chunk_index + 1 }}</span>
          <span v-else>{{ doc.readable ? '已脱敏' : '仅检索' }}</span>
        </template>
      </AnswerSource>
    </div>
    <template v-if="answer?.outcome === 'related'">
      <AnswerSource v-for="doc in answer.documents" :key="doc.id" :doc="doc" @navigate="emit('navigate')" />
    </template>
    <button v-if="answer?.outcome === 'none'" class="link" @click="emit('reset')">换个关键词</button>
    <div v-if="canFeedback" class="feedback" role="group" aria-label="回答反馈">
      <button v-for="choice in choices" :key="choice" :aria-pressed="answer?.feedback === choice" :disabled="saving"
        @click="feedback(choice)">{{ choice }}</button>
      <span v-if="feedbackFailed" role="alert">反馈未保存，请重试</span>
      <span v-else-if="answer?.feedback" role="status">反馈已保存</span>
    </div>
    <PreviewWatermark v-if="answer?.watermarked" />
  </section>
</template>

<style scoped>
@media print { .answer.restricted { display: none; } }
.answer {
  position: relative;
  margin-block-start: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
  font-size: var(--app-text-base);
  line-height: 1.75;
  overflow-wrap: anywhere;
}
header, .feedback {
  display: flex;
  align-items: baseline;
  gap: var(--app-space-2);
  flex-wrap: wrap;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
strong { color: var(--app-ink); font-size: var(--app-text-base); font-weight: 600; }
.generated-answer {
  margin-block-end: var(--app-space-3);
  padding: var(--app-space-3);
  border-radius: var(--app-radius-md);
  background: var(--app-sidebar);
}
.generated-text { margin: var(--app-space-2) 0 0; color: var(--app-ink); white-space: pre-wrap; }
.claim, .notice, .warning, .feedback { margin: var(--app-space-2) 0 0; }
.notice, .warning {
  padding: var(--app-space-2);
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.claim { display: flex; align-items: baseline; flex-wrap: wrap; gap: var(--app-space-1); }
.quotation { color: var(--app-ink); }
.model-note { color: var(--app-ink-2); font-size: var(--app-text-sm); }
.model-note summary { width: fit-content; cursor: pointer; }
.model-note summary:focus-visible { outline: 2px solid var(--app-ink); outline-offset: 2px; }
/* The source button reveals the original quotation on hover, focus or tap.
   Preserve the full excerpt for screen readers and authorized print output. */
@media screen {
  .print-or-reader { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
}
.claim :deep(.answer-source) { min-width: 0; max-width: 100%; }
.claim :deep(.reference) {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  margin: 0;
  min-height: 32px;
  max-width: 100%;
  padding-inline: var(--app-space-2);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-sm);
  text-align: start;
  background: var(--app-surface);
  color: var(--app-ink-2);
}
.claim :deep(.reference:hover) { background: var(--app-hover); }
.source-number { font-variant-numeric: tabular-nums; }
.source-name { color: var(--app-ink); overflow-wrap: anywhere; text-decoration: underline; text-underline-offset: 3px; }
@media (max-width: 720px), (pointer: coarse) {
  .claim :deep(.reference), .answer .feedback button, .answer .link { min-height: 44px; }
}
.link {
  min-height: 28px;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--app-ink);
  font: inherit;
  text-decoration: underline;
  text-underline-offset: 3px;
  cursor: pointer;
}
.feedback button {
  min-height: 28px;
  padding-inline: var(--app-space-2);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink);
  font: inherit;
  cursor: pointer;
}
.feedback button:hover { background: var(--app-hover); }
.feedback button[aria-pressed="true"] { border-color: var(--app-focus-border); background: var(--app-selected); font-weight: 600; }
.feedback button:disabled { cursor: default; opacity: .65; }
:is(.link, .feedback button):focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
</style>
