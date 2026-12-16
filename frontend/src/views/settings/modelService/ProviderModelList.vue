<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import BankModelIcon from '@/components/BankModelIcon.vue'
import ModelFetchPanel from './ModelFetchPanel.vue'
import ModelParamsDrawer from './ModelParamsDrawer.vue'
import {
  bankModelService,
  type Connection,
  type ConnectionModel,
  type ConnectionModelType,
  type ModelCheck,
} from '@/api/bankModelService'
import {
  ModelInUseError,
  deleteModel,
  modelUsageBindingI18nKey,
  modelInUseErrorFromRequest,
  modelUsageKnowledgeBaseSection,
  modelUsageListTruncated,
  modelUsageResourceCount,
  modelUsageResourceRoute,
  type ModelUsageDetails,
  type ModelUsageResourceKind,
} from '@/api/model'
import { focusKbEditorSection } from '@/config/contextualGuides'
import { useUIStore } from '@/stores/ui'
import { formatContextWindow } from '@/utils/contextWindow'
import { validCandidateID, type BankCandidate } from '../bankModelCandidates'
import { additions, mergeCandidates, type ReleaseItem } from '../bankModelRelease'

const props = defineProps<{
  connection: Connection
  modelId?: string
  disabled?: boolean
  secondaryAction?: boolean
}>()
const emit = defineEmits<{ refresh: [] }>()
const { t } = useI18n()

const router = useRouter()
const uiStore = useUIStore()
const types: ConnectionModelType[] = ['KnowledgeQA', 'Embedding', 'Rerank', 'VLLM']
const KB_EDITOR_HOST_ROUTES = new Set([
  'home',
  'knowledgeBaseList',
  'spaceLibraries',
  'plaza',
  'knowledgeBaseDetail',
  'globalCreatChat',
  'kbCreatChat',
  'chat',
])

const editingId = ref('')
const panelMode = ref<'' | 'fetch' | 'manual'>('')
const confirmingId = ref('')
const deletingId = ref('')
const checkingIds = reactive(new Set<string>())
const rowNotices = reactive<Record<string, string>>({})
const notice = ref('')
const usageDialog = ref(false)
const usageModelName = ref('')
const usageGateMessage = ref('')
const usageConflict = ref<ModelUsageDetails | null>(null)
const releaseItems = ref<ReleaseItem[]>([])
const releaseOpen = ref(false)
const releaseStatus = ref('')

let generation = 0
let lifecycle = new AbortController()

const canEdit = computed(() => props.connection.editable && !props.disabled)
const canDelete = computed(() => canEdit.value && props.connection.scope === 'workspace')
const editingModel = computed(() => props.connection.models.find(model => model.id === editingId.value))
const groups = computed(() => types.map(type => ({
  type,
  label: typeLabel(type),
  models: props.connection.models.filter(model => model.type === type),
})).filter(group => group.models.length))
const routeMissing = computed(() => !!props.modelId &&
  !props.connection.models.some(model => model.id === props.modelId))
const releaseBase = computed<string | null>(() => {
  const raw = props.connection.base_url.trim().replace(/\/+$/, '')
  if (!raw || !/^https?:\/\//i.test(raw) || /[?#\\\s]/.test(raw)) return null
  try {
    const url = new URL(raw)
    const authority = raw.replace(/^https?:\/\//i, '').split('/')[0]
    if ((url.protocol !== 'http:' && url.protocol !== 'https:') || !url.hostname ||
        authority.includes('@') || url.username || url.password || url.search || url.hash) return null
    return raw
  } catch {
    return null
  }
})
const releaseIndex = computed(() => {
  const byModel = new Map<string, BankCandidate>()
  const releaseKeys = new Set<string>()
  const base = releaseBase.value
  if (!base || props.connection.scope !== 'workspace' || !props.connection.editable) {
    return { byModel, releaseKeys }
  }
  const provider = props.connection.provider
  for (const model of props.connection.models) {
    const type = model.type
    if (!isReleaseType(type) || model.status !== 'active' || model.check?.ok !== true ||
        !validCandidateID(model.name)) continue
    let candidate: BankCandidate
    if (type === 'Embedding') {
      const dimension = model.dimension
      if (!dimension || !Number.isInteger(dimension) || dimension < 128 || dimension > 4096) continue
      candidate = { name: model.name, type, provider, base, dimension }
    } else {
      candidate = { name: model.name, type, provider, base }
    }
    byModel.set(model.id, candidate)
    releaseKeys.add(releaseKey(candidate))
  }
  return { byModel, releaseKeys }
})
const releaseableModels = computed(() =>
  props.connection.models.filter(model => releaseIndex.value.byModel.has(model.id)))
const validReleaseItems = computed(() =>
  releaseItems.value.filter(item => releaseIndex.value.releaseKeys.has(releaseKey(item))))
const releaseFragment = computed(() => additions(validReleaseItems.value))

function errorText(reason: unknown, fallback: string) {
  if (typeof reason === 'string' && reason.trim()) return reason.trim()
  if (reason && typeof reason === 'object') {
    const value = reason as { message?: unknown; error?: unknown }
    if (typeof value.message === 'string' && value.message.trim()) return value.message.trim()
    if (typeof value.error === 'string' && value.error.trim()) return value.error.trim()
    if (value.error && typeof value.error === 'object') {
      const nested = (value.error as { message?: unknown }).message
      if (typeof nested === 'string' && nested.trim()) return nested.trim()
    }
  }
  return fallback
}
function alive(connectionId: string, turn: number) {
  return props.connection.id === connectionId && generation === turn && !lifecycle.signal.aborted
}
function modelLabel(model: ConnectionModel) {
  return model.display_name.trim() || model.name
}
function typeLabel(value: ConnectionModelType) {
  if (value === 'KnowledgeQA') return t('modelSettings.service.common.types.qa')
  if (value === 'Embedding') return t('modelSettings.service.common.types.embedding')
  if (value === 'Rerank') return t('modelSettings.service.common.types.rerank')
  return t('modelSettings.service.common.types.vision')
}
function displayDiffers(model: ConnectionModel) {
  return !!model.display_name.trim() && model.display_name.trim() !== model.name
}
function isReleaseType(type: ConnectionModelType): type is BankCandidate['type'] {
  return type === 'KnowledgeQA' || type === 'Embedding' || type === 'Rerank'
}
function releaseKey(item: BankCandidate) {
  return JSON.stringify([item.name, item.type, item.provider, item.base, item.dimension ?? null])
}
function releaseCandidate(model: ConnectionModel): BankCandidate | null {
  return releaseIndex.value.byModel.get(model.id) ?? null
}
function isLockedVector(model: ConnectionModel) {
  return model.type === 'Embedding' && (model.usage.libraries > 0 || model.locked_fields.length > 0 ||
    model.usage.default_for.includes('embedding'))
}
function vectorUnavailable(model: ConnectionModel) {
  return model.type === 'Embedding' && model.usage.libraries > 0 && model.check?.ok === false
}
function lockText(model: ConnectionModel) {
  return model.usage.libraries > 0
    ? t('modelSettings.service.list.lockLibraries', { count: model.usage.libraries })
    : t('modelSettings.service.list.lockIdentity')
}
function slotLabels(model: ConnectionModel) {
  return model.usage.default_for.map(slot => {
    if (slot === 'text') return t('modelSettings.service.list.slotText')
    if (slot === 'embedding') return t('modelSettings.service.common.types.embedding')
    if (slot === 'rerank') return t('modelSettings.service.common.types.rerank')
    return slot
  }).filter(Boolean).join(t('modelSettings.service.list.separator'))
}
function formatDateTime(value: string) {
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}
function checkInfo(model: ConnectionModel) {
  if (!model.check) return { kind: 'muted', text: t('modelSettings.service.common.checks.unchecked') }
  const text = model.check.ok
    ? t('modelSettings.service.common.checks.passed')
    : t('modelSettings.service.common.checks.failed')
  const time = formatDateTime(model.check.at)
  return {
    kind: model.check.ok ? 'ok' : 'bad',
    text: [text, time].filter(Boolean).join(' · '),
    title: `${text} · ${model.check.latency_ms} ms${time ? ` · ${time}` : ''}`,
  }
}
async function checkOne(model: ConnectionModel) {
  if (props.disabled || checkingIds.has(model.id)) return
  const connectionId = props.connection.id
  const turn = generation
  checkingIds.add(model.id)
  delete rowNotices[model.id]
  notice.value = ''
  try {
    const check: ModelCheck = await bankModelService.checkModel(model.id, lifecycle.signal)
    if (!alive(connectionId, turn)) return
    notice.value = check.ok
      ? t('modelSettings.service.list.checkPassedNotice', { name: modelLabel(model) })
      : t('modelSettings.service.list.checkFailedNotice', { name: modelLabel(model) })
    emit('refresh')
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const detail = errorText(reason, t('modelSettings.service.common.checks.failed'))
    rowNotices[model.id] = t('modelSettings.service.list.checkRequestFailed', { reason: detail })
  } finally {
    if (generation === turn) checkingIds.delete(model.id)
  }
}

function openParams(model: ConnectionModel) {
  if (props.disabled) return
  delete rowNotices[model.id]
  editingId.value = model.id
}
function closeParams() {
  editingId.value = ''
}
function onParamsSaved(result: { id: string; check?: ModelCheck; checkError?: string }) {
  const model = props.connection.models.find(item => item.id === result.id)
  const name = model ? modelLabel(model) : result.id
  editingId.value = ''
  if (result.checkError) {
    notice.value = t('modelSettings.service.list.saveCheckError', { name, reason: result.checkError })
  } else if (result.check?.ok === false) {
    notice.value = t('modelSettings.service.list.saveCheckFailed', { name })
  } else {
    notice.value = t('modelSettings.service.list.savePassed', { name })
  }
  emit('refresh')
}

function openUsageNotice(model: ConnectionModel, message: string) {
  usageModelName.value = modelLabel(model)
  usageGateMessage.value = message
  usageConflict.value = null
  usageDialog.value = true
}
function requestDelete(model: ConnectionModel) {
  if (!canDelete.value) return
  delete rowNotices[model.id]
  if (model.type === 'Embedding' && (model.usage.libraries > 0 || model.locked_fields.length > 0 ||
      model.usage.default_for.includes('embedding'))) {
    openUsageNotice(model, model.usage.libraries > 0
      ? t('modelSettings.service.list.deleteBlockedVector', { count: model.usage.libraries })
      : t('modelSettings.service.list.deleteBlockedDefaultVector'))
    return
  }
  if (model.usage.default_for.length) {
    openUsageNotice(model, t('modelSettings.service.list.deleteBlockedDefault'))
    return
  }
  confirmingId.value = model.id
}
async function confirmDelete(model: ConnectionModel) {
  if (!canDelete.value || deletingId.value) return
  const connectionId = props.connection.id
  const turn = generation
  deletingId.value = model.id
  confirmingId.value = ''
  delete rowNotices[model.id]
  try {
    await deleteModel(model.id)
    if (!alive(connectionId, turn)) return
    notice.value = t('modelSettings.service.list.deleted', { name: modelLabel(model) })
    emit('refresh')
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const conflict = reason instanceof ModelInUseError ? reason : modelInUseErrorFromRequest(reason)
    if (conflict) {
      usageModelName.value = modelLabel(model)
      usageGateMessage.value = ''
      usageConflict.value = conflict.details
      usageDialog.value = true
    } else {
      const detail = errorText(reason, t('modelSettings.service.common.retryLater'))
      rowNotices[model.id] = t('modelSettings.service.list.deleteFailed', { reason: detail })
    }
  } finally {
    if (generation === turn) deletingId.value = ''
  }
}

async function openUsageResource(kind: ModelUsageResourceKind, id: string, bindings: readonly string[] = []) {
  const section = kind === 'knowledge_base' ? modelUsageKnowledgeBaseSection(bindings) : undefined
  const routeName = router.currentRoute.value.name
  const canFocusExisting = kind === 'knowledge_base' && !!section && uiStore.showKBEditorModal &&
    uiStore.currentKBId === id && typeof routeName === 'string' && KB_EDITOR_HOST_ROUTES.has(routeName)
  usageDialog.value = false
  uiStore.closeSettings()
  await nextTick()
  if (canFocusExisting && section) {
    focusKbEditorSection(section)
    return
  }
  if (kind === 'knowledge_base') {
    uiStore.closeKBEditor()
    await nextTick()
  }
  await router.push(modelUsageResourceRoute(kind, id, bindings))
  if (kind === 'knowledge_base' && section) uiStore.openKBSettings(id, section)
}

function openPanel(mode: 'fetch' | 'manual') {
  if (!canEdit.value) return
  notice.value = ''
  panelMode.value = mode
}
function closePanel() {
  panelMode.value = ''
}
function onPanelRefresh() {
  emit('refresh')
}
function addToRelease(model: ConnectionModel) {
  const candidate = releaseCandidate(model)
  if (!candidate) {
    rowNotices[model.id] = t('modelSettings.service.list.releaseNeedPass')
    return
  }
  reconcileRelease()
  releaseItems.value = mergeCandidates(releaseItems.value, [candidate])
  releaseOpen.value = true
  releaseStatus.value = ''
}
function addAllToRelease() {
  const candidates = Array.from(releaseIndex.value.byModel.values())
  if (!candidates.length) return
  reconcileRelease()
  releaseItems.value = mergeCandidates(releaseItems.value, candidates)
  releaseOpen.value = true
  releaseStatus.value = ''
}
function removeRelease(id: string) {
  releaseItems.value = releaseItems.value.filter(item => item.id !== id)
  releaseStatus.value = ''
}
function clearRelease() {
  releaseItems.value = []
  releaseOpen.value = false
  releaseStatus.value = ''
}
async function copyRelease() {
  reconcileRelease()
  const text = releaseFragment.value
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    if (releaseFragment.value === text) releaseStatus.value = t('modelSettings.service.list.releaseCopied')
  } catch {
    releaseStatus.value = t('modelSettings.service.list.releaseCopyFailed')
  }
}
function reconcileRelease() {
  if (!releaseItems.value.length) return
  const current = validReleaseItems.value
  if (current.length === releaseItems.value.length) return
  releaseItems.value = current
  releaseStatus.value = ''
  if (!current.length) releaseOpen.value = false
}

function openRouteModel() {
  if (props.modelId && props.connection.models.some(model => model.id === props.modelId)) {
    editingId.value = props.modelId
  }
}
function resetConnectionState() {
  generation++
  lifecycle.abort()
  lifecycle = new AbortController()
  checkingIds.clear()
  deletingId.value = ''
  confirmingId.value = ''
  editingId.value = ''
  panelMode.value = ''
  usageDialog.value = false
  usageConflict.value = null
  usageGateMessage.value = ''
  usageModelName.value = ''
  notice.value = ''
  releaseItems.value = []
  releaseOpen.value = false
  releaseStatus.value = ''
  for (const key of Object.keys(rowNotices)) delete rowNotices[key]
  openRouteModel()
}

watch(() => props.modelId, id => {
  editingId.value = id && props.connection.models.some(model => model.id === id) ? id : ''
}, { immediate: true })
watch(() => props.connection.id, resetConnectionState)
watch(releaseIndex, reconcileRelease, { immediate: true })
onBeforeUnmount(() => {
  generation++
  lifecycle.abort()
})
</script>

<template>
  <section class="provider-models" :aria-label="$t('modelSettings.service.list.regionAria')">
    <header class="models-head">
      <div class="models-title">
        <h3>{{ $t('modelSettings.service.list.title') }}</h3>
        <span>{{ $t('modelSettings.service.list.modelCount', { count: connection.models.length }) }}</span>
      </div>
      <div class="head-actions">
        <button type="button" class="secondary-btn" :class="{ 'fetch-primary': !secondaryAction && canEdit }" :disabled="!canEdit" @click="openPanel('fetch')">
          {{ $t('modelSettings.service.fetch.title') }}
        </button>
        <button type="button" class="secondary-btn" :disabled="!canEdit" @click="openPanel('manual')">
          {{ $t('modelSettings.service.list.manual') }}
        </button>
      </div>
    </header>
    <p v-if="!connection.editable" class="notice" role="status">{{ $t('modelSettings.service.list.localReadOnly') }}</p>
    <p v-if="routeMissing" class="warning" role="status">{{ $t('modelSettings.service.list.modelMissing') }}</p>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <p v-if="!connection.models.length" class="empty-state">{{ $t('modelSettings.service.list.empty') }}</p>

    <section v-for="group in groups" :key="group.type" class="model-group">
      <h4>{{ group.label }}<span>{{ group.models.length }}</span></h4>
      <ul class="model-list">
        <li v-for="model in group.models" :key="model.id" class="model-row">
          <div class="row-main">
            <BankModelIcon :provider="connection.provider" :model="model.name" :size="18" />
            <div class="row-text">
              <div class="name-line">
                <strong>{{ modelLabel(model) }}</strong>
                <span v-if="displayDiffers(model)" class="mono">{{ model.name }}</span>
              </div>
              <div class="meta-line">
                <span v-if="model.type === 'Embedding'">
                  {{ model.dimension
                    ? $t('modelSettings.service.common.dimensionValue', { value: model.dimension })
                    : $t('modelSettings.service.list.dimensionUnknown') }}
                </span>
                <span v-else-if="model.type === 'KnowledgeQA' || model.type === 'VLLM'">
                  {{ $t('modelSettings.service.list.contextSummary', {
                    value: formatContextWindow(model.context_window)
                  }) }}
                </span>
                <span :class="['check-status', checkInfo(model).kind]" :title="checkInfo(model).title">
                  {{ checkInfo(model).text }}
                </span>
                <span v-if="model.usage.default_for.length" class="badge">
                  {{ $t('modelSettings.service.list.defaultSlots', { labels: slotLabels(model) }) }}
                </span>
                <span v-if="isLockedVector(model)" class="lock-badge">
                  <KxzIcon name="lock-on" size="12px" aria-hidden="true" />{{ lockText(model) }}
                </span>
              </div>
            </div>
          </div>
          <div class="row-actions">
            <button v-if="connection.scope === 'workspace' && releaseCandidate(model)" type="button" class="link-btn"
              @click="addToRelease(model)">{{ $t('modelSettings.service.list.addRelease') }}</button>
            <button type="button" class="link-btn" :disabled="!!disabled || checkingIds.has(model.id)"
              @click="checkOne(model)">
              {{ checkingIds.has(model.id)
                ? $t('modelSettings.service.common.checks.checking')
                : $t('modelSettings.service.common.checks.check') }}
            </button>
            <button type="button" class="link-btn" :disabled="!!disabled" @click="openParams(model)">
              {{ $t('modelSettings.service.list.params') }}
            </button>
            <button v-if="connection.scope === 'workspace'" type="button" class="link-btn danger"
              :disabled="!canDelete || !!deletingId" @click="requestDelete(model)">
              {{ $t('modelSettings.service.list.delete') }}
            </button>
          </div>
          <p v-if="rowNotices[model.id]" class="row-error" role="alert">{{ rowNotices[model.id] }}</p>
          <p v-if="vectorUnavailable(model)" class="warning" role="alert">
            {{ $t('modelSettings.service.common.vectorUnavailable', { count: model.usage.libraries }) }}
          </p>
          <div v-if="confirmingId === model.id" class="confirm-bar" role="alert">
            <span>{{ $t('modelSettings.service.list.confirmDelete', { name: modelLabel(model) }) }}</span>
            <button type="button" class="danger-btn" :disabled="deletingId === model.id" @click="confirmDelete(model)">
              {{ $t('modelSettings.service.list.confirmDeleteButton') }}
            </button>
            <button type="button" class="link-btn" :disabled="deletingId === model.id" @click="confirmingId = ''">
              {{ $t('modelSettings.service.common.cancel') }}
            </button>
          </div>
        </li>
      </ul>
    </section>

    <section v-if="connection.scope === 'workspace'" class="release-entry">
      <div>
        <strong>{{ $t('modelSettings.service.list.privateTitle') }}</strong>
        <p>{{ $t('modelSettings.service.list.privateHint') }}</p>
      </div>
      <button type="button" class="secondary-btn" :disabled="!releaseableModels.length" @click="addAllToRelease">
        {{ $t('modelSettings.service.list.exportAll', { count: releaseableModels.length }) }}
      </button>
    </section>

    <section v-if="releaseItems.length" class="release-panel"
      :aria-label="$t('modelSettings.service.list.releaseTitle')">
      <header class="release-head">
        <strong>{{ $t('modelSettings.service.list.releaseTitle') }}</strong>
        <span>{{ $t('modelSettings.service.list.releaseCount', { count: releaseItems.length }) }}</span>
        <button type="button" class="link-btn" @click="copyRelease">{{ $t('modelSettings.service.list.releaseCopy') }}</button>
        <button type="button" class="link-btn" @click="clearRelease">
          {{ $t('modelSettings.service.list.releaseClear') }}
        </button>
      </header>
      <p class="hint">{{ $t('modelSettings.service.list.releaseNote') }}</p>
      <p v-if="releaseStatus" class="notice" role="status">{{ releaseStatus }}</p>
      <ul class="release-list">
        <li v-for="item in releaseItems" :key="item.id">
          <div>
            <strong>{{ item.name }}</strong>
            <small>
              {{ typeLabel(item.type) }} · {{ item.provider }} · {{ item.base }}
              <template v-if="item.dimension">
                · {{ $t('modelSettings.service.common.dimensionValue', { value: item.dimension }) }}
              </template>
            </small>
          </div>
          <button type="button" class="link-btn" @click="removeRelease(item.id)">
            {{ $t('modelSettings.service.common.remove') }}
          </button>
        </li>
      </ul>
      <details v-if="releaseOpen" open>
        <summary>{{ $t('modelSettings.service.list.releaseDetail') }}</summary>
        <pre>{{ releaseFragment }}</pre>
      </details>
    </section>

    <t-dialog attach="body" placement="center" v-model:visible="usageDialog"
      :header="$t('modelSettings.service.list.usageTitle')"
      :footer="false" width="min(640px, calc(100vw - 32px))" destroy-on-close>
      <div class="usage-dialog">
        <p class="hint">{{ $t('modelSettings.service.list.usageDescription', { name: usageModelName }) }}</p>
        <p v-if="usageGateMessage" class="warning" role="alert">{{ usageGateMessage }}</p>
        <div v-if="usageConflict" class="usage-groups">
          <section v-if="usageConflict.knowledge_bases.length">
            <h4>
              {{ $t('modelSettings.service.list.usageLibraries', {
                count: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </h4>
            <ul>
              <li v-for="resource in usageConflict.knowledge_bases" :key="resource.id">
                <div class="usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="bindings">
                    <span v-for="(binding, index) in resource.bindings" :key="`${binding}-${index}`">
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </span>
                  </div>
                </div>
                <button type="button" class="link-btn"
                  @click="openUsageResource('knowledge_base', resource.id, resource.bindings)">
                  {{ $t('modelSettings.service.list.openConfig') }}
                </button>
              </li>
            </ul>
            <p v-if="modelUsageListTruncated(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)" class="hint">
              {{ $t('modelSettings.service.list.usageTruncated', {
                shown: usageConflict.knowledge_bases.length,
                total: modelUsageResourceCount(usageConflict.knowledge_bases, usageConflict.knowledge_base_total)
              }) }}
            </p>
          </section>
          <section v-if="usageConflict.agents.length">
            <h4>
              {{ $t('modelSettings.service.list.usageAgents', {
                count: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
              }) }}
            </h4>
            <ul>
              <li v-for="resource in usageConflict.agents" :key="resource.id">
                <div class="usage-resource">
                  <strong>{{ resource.name || resource.id }}</strong>
                  <div class="bindings">
                    <span v-for="(binding, index) in resource.bindings" :key="`${binding}-${index}`">
                      {{ $t(modelUsageBindingI18nKey(binding)) }}
                    </span>
                  </div>
                </div>
                <button type="button" class="link-btn"
                  @click="openUsageResource('agent', resource.id, resource.bindings)">
                  {{ $t('modelSettings.service.list.openConfig') }}
                </button>
              </li>
            </ul>
            <p v-if="modelUsageListTruncated(usageConflict.agents, usageConflict.agent_total)" class="hint">
              {{ $t('modelSettings.service.list.usageTruncated', {
                shown: usageConflict.agents.length,
                total: modelUsageResourceCount(usageConflict.agents, usageConflict.agent_total)
              }) }}
            </p>
          </section>
          <section v-if="usageConflict.long_term_memory.bindings.length">
            <h4>{{ $t('modelSettings.service.list.usageMemory') }}</h4>
            <div class="bindings">
              <span v-for="(binding, index) in usageConflict.long_term_memory.bindings" :key="`${binding}-${index}`">
                {{ $t(modelUsageBindingI18nKey(binding)) }}
              </span>
            </div>
          </section>
        </div>
        <div class="dialog-actions">
          <button type="button" class="secondary-btn" @click="usageDialog = false">
            {{ $t('modelSettings.service.common.close') }}
          </button>
        </div>
      </div>
    </t-dialog>

    <ModelFetchPanel v-if="panelMode" :key="`${connection.id}:${panelMode}`" :connection="connection"
      :initial-mode="panelMode" @close="closePanel" @refresh="onPanelRefresh" />
    <ModelParamsDrawer v-if="editingModel" :key="`${connection.id}:${editingModel.id}`" :connection="connection"
      :model="editingModel" :disabled="!!disabled || !connection.editable"
      @close="closeParams" @saved="onParamsSaved" />
  </section>
</template>

<style scoped>
.provider-models {
  container-type: inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-3);
  color: var(--app-ink);
  font-size: var(--app-text-sm);
  line-height: 1.55;
}
.models-head,
.models-title,
.head-actions,
.row-main,
.row-actions,
.name-line,
.meta-line,
.confirm-bar,
.release-head,
.release-list li,
.release-entry,
.bindings,
.usage-resource,
.dialog-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.models-head,
.release-entry,
.release-head,
.release-list li {
  flex-wrap: wrap;
  justify-content: space-between;
}
.models-title h3 {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
}
.models-title span,
.hint,
.row-error,
.empty-state {
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.head-actions { margin-left: auto; flex-wrap: wrap; }
.model-group { display: grid; gap: var(--app-space-2); }
.model-group h4 {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-weight: 500;
}
.model-group h4::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--app-line);
}
.model-group h4 span { color: var(--app-ink-3); }
.model-list {
  display: grid;
  gap: var(--app-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}
.model-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--app-space-2) var(--app-space-3);
  align-items: center;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-bg);
  box-shadow: var(--app-elev-1);
}
.row-main { align-items: flex-start; }
.row-text { display: grid; gap: var(--app-space-1); min-width: 0; }
.name-line { flex-wrap: wrap; gap: var(--app-space-1) var(--app-space-2); }
.name-line strong { overflow-wrap: anywhere; font-size: var(--app-text-base); font-weight: 600; }
.mono {
  color: var(--app-ink-2);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-sm);
  overflow-wrap: anywhere;
}
.meta-line {
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.check-status {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
  font-size: var(--app-text-xs);
}
.check-status::before { width: 6px; height: 6px; border-radius: 50%; background: currentColor; content: ""; }
.check-status.ok { background: var(--app-status-ok-bg); color: var(--app-status-ok); }
.check-status.bad { background: var(--app-status-danger-bg); color: var(--app-status-danger); }
.badge,
.lock-badge,
.bindings span {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
  color: var(--app-ink);
  font-size: var(--app-text-xs);
  white-space: nowrap;
}
.lock-badge { color: var(--app-ink-2); }
.row-actions { flex-wrap: wrap; justify-content: flex-end; }
.link-btn,
.secondary-btn,
.danger-btn {
  min-height: 30px;
  padding: var(--app-space-1) var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
}
.secondary-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  min-height: 32px;
  padding-inline: var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  background: var(--app-bg);
}
.danger-btn { background: var(--app-status-danger); color: var(--app-bg); padding-inline: var(--app-space-3); }
.link-btn.danger { color: var(--app-status-danger); }
button:disabled { opacity: .55; cursor: default; }
button:focus-visible,
summary:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.row-error,
.warning,
.notice {
  grid-column: 1 / -1;
  margin: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  overflow-wrap: anywhere;
}
.row-error { color: var(--app-status-danger); background: var(--app-status-danger-bg); }
.warning { background: var(--app-status-pending-bg); color: var(--app-status-pending); }
.notice { background: var(--app-surface); color: var(--app-ink-2); }
.confirm-bar {
  grid-column: 1 / -1;
  flex-wrap: wrap;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
}
.confirm-bar span { flex: 1 1 220px; }
.empty-state {
  padding: var(--app-space-4);
  text-align: center;
  border: 1px dashed var(--app-line-strong);
  border-radius: var(--app-radius-xl);
}
.release-entry,
.release-panel {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: var(--app-space-3);
  align-items: center;
  padding: var(--app-space-3) var(--app-space-4);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-surface);
}
.release-entry strong,
.release-panel strong { color: var(--app-ink); }
.release-entry p { margin: var(--app-space-1) 0 0; color: var(--app-ink-2); }
.release-panel { grid-template-columns: minmax(0, 1fr); background: var(--app-bg); }
.release-head span { color: var(--app-ink-2); margin-right: auto; }
.release-list { display: grid; gap: var(--app-space-2); margin: 0; padding: 0; list-style: none; }
.release-list li { padding: var(--app-space-2) 0; border-top: 1px solid var(--app-line); }
.release-list small { display: block; color: var(--app-ink-2); overflow-wrap: anywhere; }
details summary { cursor: pointer; color: var(--app-ink); font-weight: 500; }
pre {
  margin: var(--app-space-2) 0 0;
  max-height: 260px;
  padding: var(--app-space-3);
  overflow: auto;
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-sm);
}
.usage-dialog { display: grid; gap: var(--app-space-3); }
.usage-groups { display: grid; gap: var(--app-space-4); max-height: min(55vh, 480px); overflow-y: auto; }
.usage-groups h4 { margin: 0 0 var(--app-space-2); color: var(--app-ink); font-size: var(--app-text-base); }
.usage-groups ul { display: grid; gap: var(--app-space-2); margin: 0; padding: 0; list-style: none; }
.usage-groups li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
}
.usage-resource { align-items: flex-start; flex-direction: column; gap: var(--app-space-1); min-width: 0; }
.usage-resource strong { overflow-wrap: anywhere; }
.bindings { flex-wrap: wrap; gap: var(--app-space-1); }
.dialog-actions { justify-content: flex-end; }
@container (max-width: 560px) {
  .model-row { grid-template-columns: minmax(0, 1fr); padding-inline: var(--app-space-3); }
  .row-actions { justify-content: flex-start; }
  .release-entry { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 720px) {
  .link-btn,
  .secondary-btn,
  .danger-btn { min-height: 44px; }
}

.fetch-primary {
  border-color: var(--app-ink);
  background: var(--app-ink);
  color: var(--app-surface);
}
@media (hover: hover) {
  .fetch-primary:hover { opacity: .88; }
  .secondary-btn:not(.fetch-primary):not(:disabled):hover,
  .link-btn:not(:disabled):hover { background: var(--app-hover); }
}
</style>
