<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId } from 'vue'
import { useRouter } from 'vue-router'
import { atLeast, bankSpace, type AnswerCitation, type AnswerDocument } from '@/api/bankSpace'
import { getKnowledgeDetails } from '@/api/knowledge-base'
import { readerSource } from './readerSource'
import StatusBadge from './StatusBadge.vue'

const props = defineProps<{ doc: AnswerDocument; citation?: AnswerCitation; number?: number; auditId?: string }>()
const emit = defineEmits<{ navigate: [] }>()
const router = useRouter()
const sourceId = useId()
const trigger = ref<HTMLButtonElement>()
const expanded = ref(false)
const checking = ref(false)
const notice = ref('')
const masked = computed(() => /〔已脱敏〕|＊/.test(props.citation?.sentence || ''))
const readable = computed(() => props.doc.readable && !masked.value)
const request = new AbortController()
onBeforeUnmount(() => request.abort())

function dismiss(event: KeyboardEvent) {
  if (!expanded.value || !trigger.value) return
  event.preventDefault()
  event.stopPropagation()
  trigger.value.focus()
  expanded.value = false
}

function leave(event: FocusEvent | PointerEvent) {
  const container = event.currentTarget as HTMLElement
  if (event.type === 'focusout' && container.contains(event.relatedTarget as Node | null)) return
  if ('pointerType' in event && (event.pointerType === 'touch' || container.matches(':focus-within'))) return
  if (!checking.value && !notice.value) expanded.value = false
}

async function checkSource(doc: AnswerDocument, citation?: AnswerCitation) {
  const { signal } = request
  if (props.auditId !== undefined) {
    const history = await bankSpace.answerHistory(signal)
    const record = history.find(entry => entry.id === props.auditId)
    const current = record?.documents.find(item => item.id === doc.id && item.kb_id === doc.kb_id)
    if (!current?.readable || current.revision !== doc.revision || current.updated_at !== doc.updated_at ||
      !citation || !record?.citations.some(item => item.document_id === doc.id && item.chunk_id === citation.chunk_id &&
        item.chunk_index === citation.chunk_index && item.revision === citation.revision &&
        item.start === citation.start && item.end === citation.end && item.sentence === citation.sentence)) {
      return '来源权限或原文有变动，请刷新问答审计后核对。'
    }
    return ''
  }
  const access = await bankSpace.myAccess(doc.kb_id, signal)
  if (signal.aborted || !access.can_preview || !atLeast(access.level, 'read')) return '当前没有原文阅读权限。'
  const reply = await getKnowledgeDetails(doc.id)
  const detail = reply?.data
  if (!reply?.success || detail?.id !== doc.id || detail.knowledge_base_id !== doc.kb_id ||
    detail.parse_status !== 'completed' || detail.enable_status !== 'enabled' ||
    (detail.document_revision ?? 0) !== doc.revision || detail.updated_at !== doc.updated_at) {
    return '原文有变动或已不可用，请重新提问。'
  }
  return ''
}

function atDocument(doc: AnswerDocument) {
  const route = router.currentRoute.value
  return route.name === 'knowledgeBaseDetail' && route.params.kbId === doc.kb_id && route.query.knowledge_id === doc.id
}

async function openSource() {
  expanded.value = true
  const { doc, citation } = props
  if (!readable.value || checking.value || (citation && citation.document_id !== doc.id)) return
  checking.value = true
  notice.value = ''
  const target = citation ? { id: doc.id, kbId: doc.kb_id, updatedAt: doc.updated_at, citation } : undefined
  try {
    notice.value = await checkSource(doc, citation)
    if (notice.value || request.signal.aborted) return
    readerSource.value = target
    if (atDocument(doc)) {
      window.dispatchEvent(new CustomEvent('weknora:open-knowledge', { detail: { kbId: doc.kb_id, knowledgeId: doc.id } }))
    } else {
      const failure = await router.push({ name: 'knowledgeBaseDetail', params: { kbId: doc.kb_id }, query: { knowledge_id: doc.id } })
      if (failure || !atDocument(doc)) {
        if (readerSource.value === target) readerSource.value = undefined
        notice.value = '未能打开来源，请重试。'
        return
      }
    }
    emit('navigate')
  } catch {
    if (readerSource.value === target) readerSource.value = undefined
    notice.value = '未能确认来源和阅读权限，请刷新后重试。'
  } finally {
    checking.value = false
  }
}
</script>

<template>
  <span class="answer-source" @pointerleave="leave" @focusout="leave" @keydown.esc="dismiss">
    <button v-if="citation" ref="trigger" type="button" class="reference" :aria-controls="sourceId"
      :aria-expanded="expanded" :aria-label="`引用 ${number}，${readable ? '查看原文' : '查看来源'}${$slots.reference ? '：' + doc.title : ''}`"
      @mouseenter="expanded = true" @focus="expanded = true" @click="openSource">
      <slot name="reference" :readable="readable">{{ auditId ? `[${number}]` : number }}</slot>
    </button>
    <slot />
    <span v-if="!citation || expanded" :id="sourceId" class="source">
      <button v-if="readable" type="button" class="link" :aria-disabled="checking" @click="openSource">
        {{ doc.title }} <KxzIcon v-if="citation" name="arrow-right" />
      </button>
      <span v-else>{{ doc.title }}{{ !doc.readable ? ' · 仅检索' : ' · 摘句已脱敏，无法定位原文。' }}</span>
      <span v-if="citation" class="metadata">{{ [doc.library, doc.department, doc.number, doc.version, doc.updated_at.slice(0, 10)].filter(Boolean).join(' · ') }}</span>
      <span v-else> · {{ doc.library }}</span>
      <StatusBadge v-if="doc.classification !== undefined" :label="doc.classification || '未标注'" />
      <StatusBadge v-if="doc.overdue" label="周期复核逾期" />
      <span v-if="citation && doc.valid_through"> 有效至 {{ doc.valid_through }}</span>
      <span v-if="citation" class="excerpt">{{ citation.sentence }}</span>
      <span v-if="checking" role="status">正在核对来源权限和版本…</span>
      <span v-else-if="notice" role="alert">{{ notice }}</span>
    </span>
  </span>
</template>

<style scoped>
button{font:inherit;cursor:pointer;color:inherit;border:0;background:none;padding:0}
.reference{min-width:24px;min-height:24px;margin-left:var(--app-space-1);font-size:var(--app-text-sm);border-radius:var(--app-radius-pill);background:var(--app-selected)}
button:focus-visible{outline:2px solid var(--td-brand-color);outline-offset:2px}
.source{display:block;margin-block:var(--app-space-2);padding:var(--app-space-2);border-left:2px solid var(--app-line-strong);font-size:var(--app-text-sm);background:var(--app-bg);color:var(--app-ink-2)}
.link{font-weight:500;color:var(--app-ink);text-decoration:underline;text-underline-offset:3px;text-align:left;overflow-wrap:anywhere}
.metadata,.excerpt,[role]{display:block}
.excerpt{margin-top:var(--app-space-1)}
[role=alert]{color:var(--app-status-pending)}
@media(pointer:coarse){.reference{min-width:36px;min-height:36px}}
</style>
