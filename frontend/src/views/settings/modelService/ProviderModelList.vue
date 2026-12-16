<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { MessagePlugin } from 'tdesign-vue-next'
import ModelFetchPanel from './ModelFetchPanel.vue'
import ModelParamsDrawer from './ModelParamsDrawer.vue'
import ModelTypeBadge from './ModelTypeBadge.vue'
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
const usageDialog = ref(false)
const usageModelName = ref('')
const usageGateMessage = ref('')
const usageConflict = ref<ModelUsageDetails | null>(null)

let generation = 0
let lifecycle = new AbortController()

const canEdit = computed(() => props.connection.editable && !props.disabled)
function canDelete(model: ConnectionModel) {
  return canEdit.value && model.deletable === true
}
const editingModel = computed(() => props.connection.models.find(model => model.id === editingId.value))
const groups = computed(() => types.map(type => {
  const models = props.connection.models.filter(model => model.type === type)
  return {
    type,
    label: typeLabel(type),
    models,
    showHeading: models.length > 1,
  }
}).filter(group => group.models.length))
const routeMissing = computed(() => !!props.modelId &&
  !props.connection.models.some(model => model.id === props.modelId))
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
    text: [text, model.check.latency_ms + ' ms'].join(' · '),
    title: `${text} · ${model.check.latency_ms} ms${time ? ` · ${time}` : ''}`,
  }
}
async function checkOne(model: ConnectionModel) {
  if (props.disabled || checkingIds.has(model.id)) return
  const connectionId = props.connection.id
  const turn = generation
  checkingIds.add(model.id)
  try {
    const check: ModelCheck = await bankModelService.checkModel(model.id, lifecycle.signal)
    if (!alive(connectionId, turn)) return
    if (check.ok) {
      MessagePlugin.success(t('modelSettings.service.list.checkPassedNotice', { name: modelLabel(model) }))
    } else {
      MessagePlugin.error(t('modelSettings.service.list.checkFailedNotice', { name: modelLabel(model) }))
    }
    emit('refresh')
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const detail = errorText(reason, t('modelSettings.service.common.checks.failed'))
    MessagePlugin.error(t('modelSettings.service.list.checkRequestFailed', { reason: detail }))
  } finally {
    if (generation === turn) checkingIds.delete(model.id)
  }
}

// Drawers are teleported and unmounted on close. Return keyboard focus to
// the calling button, not to the body behind the settings dialog.
let opener: HTMLButtonElement | null = null
function rememberOpener(event?: Event) {
  opener = (event?.currentTarget as HTMLButtonElement | null) ?? null
}
function returnFocus() {
  void nextTick(() => {
    if (!opener || panelMode.value || editingId.value || opener.disabled) return
    if (opener.isConnected && (!document.activeElement || document.activeElement === document.body)) {
      opener.focus({ preventScroll: true })
    }
    opener = null
  })
}
watch(() => props.disabled, value => { if (!value && opener) returnFocus() })

function openParams(model: ConnectionModel, event?: Event) {
  if (props.disabled) return
  rememberOpener(event)
  editingId.value = model.id
}
function closeParams() {
  editingId.value = ''
  returnFocus()
}
function onParamsSaved(result: { id: string; check?: ModelCheck; checkError?: string }) {
  const model = props.connection.models.find(item => item.id === result.id)
  const name = model ? modelLabel(model) : result.id
  closeParams()
  if (result.checkError) {
    MessagePlugin.error(t('modelSettings.service.list.saveCheckError', { name, reason: result.checkError }))
  } else if (result.check?.ok === false) {
    MessagePlugin.error(t('modelSettings.service.list.saveCheckFailed', { name }))
  } else {
    MessagePlugin.success(t('modelSettings.service.list.savePassed', { name }))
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
  if (!canDelete(model)) return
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
  if (!canDelete(model) || deletingId.value || confirmingId.value !== model.id) return
  if (isLockedVector(model) || model.usage.default_for.length) {
    confirmingId.value = ''
    requestDelete(model)
    return
  }
  const connectionId = props.connection.id
  const turn = generation
  deletingId.value = model.id
  confirmingId.value = ''
  try {
    await deleteModel(model.id)
    if (!alive(connectionId, turn)) return
    MessagePlugin.success(t('modelSettings.service.list.deleted', { name: modelLabel(model) }))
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
      MessagePlugin.error(t('modelSettings.service.list.deleteFailed', { reason: detail }))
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

function openPanel(mode: 'fetch' | 'manual', event?: Event) {
  if (!canEdit.value) return
  rememberOpener(event)
  panelMode.value = mode
}
function closePanel() {
  panelMode.value = ''
  returnFocus()
}
function onPanelRefresh() {
  emit('refresh')
}
function openRouteModel() {
  if (props.modelId && props.connection.models.some(model => model.id === props.modelId)) {
    editingId.value = props.modelId
  }
}
function resetConnectionState() {
  opener = null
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
  openRouteModel()
}

watch(() => props.modelId, id => {
  editingId.value = id && props.connection.models.some(model => model.id === id) ? id : ''
}, { immediate: true })
watch(() => props.connection.id, resetConnectionState)
onBeforeUnmount(() => {
  opener = null
  generation++
  lifecycle.abort()
})
</script>

<template>
  <section class="provider-models" :aria-label="$t('modelSettings.service.list.regionAria')">
    <header class="models-head">
      <div class="models-title">
        <h3>{{ $t('modelSettings.service.list.title') }}</h3>
        <span>{{ connection.models.length }}</span>
      </div>
      <div class="head-actions">
        <button type="button" class="secondary-btn" :class="{ 'fetch-primary': !secondaryAction && canEdit }" :disabled="!canEdit" @click="openPanel('fetch', $event)">
          {{ $t('modelSettings.service.fetch.title') }}
        </button>
        <button type="button" class="secondary-btn" :disabled="!canEdit" @click="openPanel('manual', $event)">
          {{ $t('modelSettings.service.list.manual') }}
        </button>
      </div>
    </header>
    <p v-if="!connection.editable" class="notice" role="status">{{ $t('modelSettings.service.list.localReadOnly') }}</p>
    <p v-if="routeMissing" class="warning" role="status">{{ $t('modelSettings.service.list.modelMissing') }}</p>
    <p v-if="!connection.models.length" class="empty-state">
      <KxzIcon name="server" size="24px" aria-hidden="true" />
      {{ $t('modelSettings.service.list.empty') }}
    </p>

    <div v-if="groups.length" class="model-list">
      <section v-for="group in groups" :key="group.type" class="model-group"
        :aria-label="group.showHeading ? undefined : group.label">
        <h4 v-if="group.showHeading" class="group-head">
          {{ group.label }} {{ group.models.length }}
        </h4>
        <ul class="model-rows">
          <li v-for="model in group.models" :key="model.id" class="model-row"
            :class="{ 'is-confirming': confirmingId === model.id }">
            <div class="row-main">
              <span class="model-logo">
                <BankModelIcon family :provider="connection.provider" :model="model.name" :size="18" />
              </span>
              <div class="name-copy">
                <div class="name-primary">
                  <strong :title="modelLabel(model)">{{ modelLabel(model) }}</strong>
                  <span v-if="displayDiffers(model)" class="mono" :title="model.name">{{ model.name }}</span>
                </div>
                <div class="meta-line">
                  <span v-if="model.type === 'Embedding'" class="param">
                    {{ model.dimension
                      ? $t('modelSettings.service.common.dimensionValue', { value: model.dimension })
                      : $t('modelSettings.service.list.dimensionUnknown') }}
                  </span>
                  <span v-else-if="model.type === 'KnowledgeQA' || model.type === 'VLLM'" class="param">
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
              <ModelTypeBadge :type="model.type" />
              <button type="button" class="link-btn" :disabled="!!disabled || checkingIds.has(model.id)"
                :aria-busy="checkingIds.has(model.id)" @click="checkOne(model)">
                {{ checkingIds.has(model.id)
                  ? $t('modelSettings.service.common.checks.checking')
                  : $t('modelSettings.service.common.checks.check') }}
              </button>
              <button type="button" class="link-btn" :disabled="!!disabled" @click="openParams(model, $event)">
                {{ $t('modelSettings.service.list.params') }}
              </button>
              <button v-if="connection.editable && model.deletable === true" type="button" class="link-btn danger"
                :disabled="!canDelete(model) || !!deletingId" @click="requestDelete(model)">
                {{ $t('modelSettings.service.list.delete') }}
              </button>
            </div>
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
    </div>

    <t-dialog attach="body" placement="center" v-model:visible="usageDialog"
      :header="$t('modelSettings.service.list.usageTitle')"
      :footer="false" width="min(var(--app-dialog-lg), calc(100vw - 32px))" destroy-on-close>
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
  min-width: 0;
  color: var(--app-ink);
  font-size: var(--app-text-sm);
  line-height: 1.55;
}
.models-head,
.models-title,
.head-actions,
.row-actions,
.row-main,
.meta-line,
.confirm-bar,
.bindings,
.usage-resource,
.dialog-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.models-head {
  flex-wrap: wrap;
  justify-content: space-between;
}
.models-title {
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--app-space-1) var(--app-space-2);
}
.models-title h3 {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 600;
  line-height: 1.35;
}
.models-title span,
.hint,
.empty-state {
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}
.head-actions { margin-left: auto; flex-wrap: wrap; }
.notice,
.warning {
  grid-column: 1 / -1;
  margin: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  overflow-wrap: anywhere;
}
.warning { background: var(--app-status-pending-bg); color: var(--app-status-pending); }
.notice { background: var(--app-sidebar); color: var(--app-ink-2); }

.model-list,
.model-group { min-width: 0; }
/* Retain heading navigation for multi-model groups. Each visible row already labels its type. */
.group-head {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: 0;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
.model-rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
.model-row {
  box-sizing: border-box;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: var(--app-space-2) var(--app-space-3);
  min-height: 56px;
  padding: 7px var(--app-space-1);
  border-top: 1px solid var(--app-line);
}
@media (hover: hover) {
  .model-row:hover { background: var(--app-hover); }
}
.model-logo {
  flex: none;
  display: grid;
  place-items: center;
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: var(--app-sidebar);
}
.row-main { gap: 10px; }
.name-copy {
  flex: 1 1 auto;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 2px;
  min-width: 0;
}
.name-primary {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.name-primary strong {
  min-width: 0;
  color: var(--app-ink);
  font-size: var(--app-text-base);
  font-weight: 600;
  line-height: 20px;
  overflow-wrap: anywhere;
}
.name-copy strong,
.mono {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.mono {
  max-width: 44%;
  font-size: var(--app-text-xs);
  color: var(--app-ink-3);
  font-family: var(--app-font-family-mono);
}
.meta-line {
  flex-wrap: wrap;
  gap: 2px var(--app-space-2);
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  line-height: 18px;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.check-status,
.lock-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-1);
  max-width: 100%;
}
.check-status::before {
  flex: none;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--app-ink-3);
  content: "";
}
.check-status.ok::before { background: var(--app-status-ok-dot); }
.check-status.bad { color: var(--app-status-danger); }
.check-status.bad::before { background: currentColor; }
.badge { color: var(--app-ink-2); }
.bindings span {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
  color: var(--app-ink);
  font-size: var(--app-text-xs);
  line-height: 18px;
  white-space: nowrap;
}
.row-actions {
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: var(--app-space-1);
}
.link-btn,
.secondary-btn,
.danger-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: var(--app-space-1);
  min-height: 30px;
  padding: var(--app-space-1) var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  line-height: 1.4;
  white-space: nowrap;
  cursor: pointer;
}
.secondary-btn {
  min-height: 32px;
  padding-inline: var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  background: var(--app-bg);
}
.danger-btn { background: var(--app-status-danger); color: var(--app-bg); padding-inline: var(--app-space-3); }
.row-actions .link-btn { padding-inline: 6px; color: var(--app-ink-2); }
.row-actions .danger:is(:hover, :focus-visible) { color: var(--app-status-danger); }
button:disabled { opacity: .55; cursor: default; }
button:focus-visible { outline: 1px solid var(--app-focus-border); outline-offset: 1px; }
.confirm-bar {
  grid-column: 1 / -1;
  flex-wrap: wrap;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
}
.confirm-bar span { flex: 1 1 220px; min-width: 0; overflow-wrap: anywhere; }
.empty-state {
  display: grid;
  justify-items: center;
  gap: var(--app-space-3);
  padding: var(--app-space-8) var(--app-space-3);
  text-align: center;
  border-top: 1px solid var(--app-line);
}
.usage-dialog { display: grid; gap: var(--app-space-3); }
.usage-groups { display: grid; gap: var(--app-space-4); max-height: min(55vh, 480px); overflow-y: auto; }
.usage-groups h4 { margin: 0 0 var(--app-space-2); color: var(--app-ink); font-size: var(--app-text-base); }
.usage-groups ul { display: grid; gap: var(--app-space-2); margin: 0; padding: 0; list-style: none; }
.usage-groups li {
  display: flex;
  flex-wrap: wrap;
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
@container (max-width: 540px) {
  .model-row { grid-template-columns: minmax(0, 1fr); row-gap: 2px; }
}
@container (max-width: 460px) {
  .head-actions { width: 100%; margin-left: 0; }
  .head-actions .secondary-btn { flex: 1 1 0; }
}
@media (max-width: 720px) {
  .link-btn,
  .secondary-btn,
  .danger-btn { min-height: 44px; }
  .row-actions .link-btn { padding-inline: var(--app-space-3); }
}

.fetch-primary {
  border-color: var(--app-ink);
  background: var(--app-ink);
  color: var(--app-surface);
}
@media (hover: hover) {
  .fetch-primary:not(:disabled):hover { opacity: .88; }
  .secondary-btn:not(.fetch-primary):not(:disabled):hover,
  .link-btn:not(:disabled):hover { background: var(--app-hover); }
  .row-actions .link-btn:not(.danger):hover { color: var(--app-ink); }
}
</style>
