<script lang="ts">
export type LegacyModel = {
  id: string
  name: string
  display_name?: string
  type: string
  status?: string
}

export type KeyCheckOutcome = {
  state: 'passed' | 'failed' | 'error' | 'skipped'
  latency_ms?: number
  error?: string
}

export type KeySubmitOutcome = {
  status: 'done' | 'confirmation' | 'failed' | 'stale'
  results: import('@/api/bankModelService').CredentialSyncResultItem[]
  checks: Record<string, KeyCheckOutcome>
  message?: string
  targets?: import('@/api/bankModelService').CredentialSyncModel[]
}

export type CheckOutcome = { ok: boolean; message: string }
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import type {
  Connection,
  ConnectionModel,
  CredentialSyncModel,
  CredentialSyncResultItem,
  InUseConflict,
} from '@/api/bankModelService'
import ProviderModelList from './ProviderModelList.vue'

type DetailConnection = Connection & { legacyModels?: LegacyModel[] }
type Draft = { display_name: string; base_url: string }

const props = withDefaults(defineProps<{
  connection: DetailConnection
  modelId?: string
  draft: Draft
  dirty?: boolean
  saving?: boolean
  loading?: boolean
  deleting?: boolean
  error?: string
  conflict?: InUseConflict | null
  credentialTargets?: CredentialSyncModel[]
  syncResults?: CredentialSyncResultItem[]
  submitKey: (apiKey: string, confirmModels: string[], signal: AbortSignal) => Promise<KeySubmitOutcome>
  retryChecks: (modelIds: string[], signal: AbortSignal) => Promise<Record<string, KeyCheckOutcome>>
  checkConnection: (signal: AbortSignal) => Promise<CheckOutcome>
}>(), {
  dirty: false,
  saving: false,
  loading: false,
  deleting: false,
  error: '',
  conflict: null,
  credentialTargets: () => [],
  syncResults: () => [],
})

const emit = defineEmits<{
  save: []
  reset: []
  toggle: [enabled: boolean]
  delete: []
  refresh: [connectionId: string]
  'new-connection': [preset: { provider: string; display_name: string; base_url: string }]
}>()

const copy = {
  scopeBank: '全行内置',
  scopeWorkspace: '工作区私有',
  enabled: '已启用',
  disabled: '已停用',
  readonly: '本地连接只读，不能修改地址、密钥或删除连接。',
  bankNotice: '全行内置连接不可删除。',
  lastName: '连接名称',
  namePlaceholder: '例如：智云网关',
  nameInvalid: '请填写 1–100 个字符。',
  baseUrl: 'API 地址',
  baseUrlPlaceholder: 'https://gateway.example/v1',
  willRequest: (url: string) => `将请求 ${url}`,
  baseInvalid: '请填写 API 地址。',
  addressVectorLock: '含被使用的向量模型，地址已锁定；请新建连接。',
  addressKeyLock: '已配置密钥，修改地址会沿用旧密钥；请新建连接。',
  newConnection: '新建连接',
  save: '保存连接',
  undo: '撤销',
  keyTitle: 'API 密钥',
  keyConfigured: '已配置',
  keyMissing: '未配置',
  keyUpdatedAt: (time: string) => ` · 更新于 ${time}`,
  saveDraftFirst: '请先保存或撤销连接信息修改，再更换密钥。',
  toggleLabel: (name: string, enabled: boolean) => `${enabled ? '停用' : '启用'} ${name}`,
  keyChange: '更换密钥',
  keyConfigure: '配置密钥',
  keyPlaceholder: '输入新的 API Key',
  keySubmit: '确认更换密钥',
  keySave: '保存密钥',
  keyRetry: '重试失败项',
  keySyncTitle: (count: number) => `将为以下 ${count} 个模型同步新密钥：`,
  keyNoModels: '当前连接暂无模型，将仅保存连接密钥。',
  keyConfirmAgain: '请核对清单并再次输入新 API Key。',
  keyRetryNotice: (count: number) => `请再次输入刚才的新 API Key，仅重试 ${count} 个失败项；已成功项保持不变。`,
  keyFailed: '密钥保存失败，请重试。',
  keySaved: '连接密钥已保存。',
  keyResultTitle: '密钥同步与复测',
  syncSummary: (ok: number, failed: number) => failed ? `已同步 ${ok} 项，失败 ${failed} 项` : `已同步 ${ok} 项`,
  synced: '已同步',
  syncFailed: '同步失败',
  checkPassed: (ms: number) => `复测通过 · ${ms} ms`,
  checkFailed: '复测未通过',
  checkError: '复测请求失败，请重试',
  checkSkipped: '未完成复测',
  checkLegacy: '历史模型仅只读保留',
  checkVllm: '视觉模型暂不支持复测',
  checkButton: '检测',
  checking: '检测中…',
  checkRequestFailed: '检测请求失败，请重试。',
  checkNeedTarget: '暂无可检测模型或可用密钥。',
  retrySync: (count: number) => `重新输入密钥并重试失败项（${count}）`,
  retryCheck: (count: number) => `重新检测未通过项（${count}）`,
  vectorUnavailable: (name: string, count: number) => `${name}：该向量模型当前不可用，影响 ${count} 个库的上传与检索。`,
  vectorUnavailableNoLibraries: (name: string) => `${name}：该向量模型当前不可用，请重新检测。`,
  legacyTitle: '历史只读模型',
  legacyHint: '历史 ASR 等模型仅只读保留，不参与编辑或复测。',
  legacyType: (type: string) => type === 'ASR' ? '语音识别 ASR' : type || '未知用途',
  readonlyTag: '只读',
  deleteHint: '删除连接会同时删除其下未被使用的模型。',
  occupiedDeleteHint: '连接内有模型仍在使用或为只读，不能删除连接。',
  deleteButton: '删除连接',
  deleteConfirmAction: '删除连接',
  cancel: '取消',
  deleteConfirm: (name: string, count: number) => count > 0
    ? `确认删除连接「${name}」及其下 ${count} 个模型？此操作不可恢复。`
    : `确认删除连接「${name}」？此操作不可恢复。`,
  lastFetch: (time: string) => `上次获取 ${time}`,
  modelCount: (count: number) => `${count} 个模型`,
  documents: (count: number) => `${count} 篇文档`,
  conflictIntro: (total: number) => `仍被 ${total} 个知识库使用的向量模型占用：`,
  conflictMore: (shown: number, total: number) => total > shown ? `另有 ${total - shown} 个未列出` : '',
  labels: {
    KnowledgeQA: '对话',
    Embedding: '向量',
    Rerank: '重排',
    VLLM: '视觉',
  } as Record<string, string>,
} as const

const normalizeBase = (value: string) => value.trim().replace(/\/+$/, '')

const models = computed(() => props.connection.models || [])
const legacyModels = computed(() => props.connection.legacyModels || [])
const totalModelCount = computed(() => models.value.length + legacyModels.value.length)
const isEditable = computed(() => props.connection.editable)
const scopeLabel = computed(() => props.connection.scope === 'bank' ? copy.scopeBank : copy.scopeWorkspace)
const addressLockedByUsage = computed(() => models.value.some(model =>
  model.type === 'Embedding' && (model.locked_fields.includes('base_url') || model.usage.libraries > 0)))
const addressLockedByKey = computed(() => props.connection.key_configured)
const addressLocked = computed(() => addressLockedByUsage.value || addressLockedByKey.value)
const addressInputDisabled = computed(() => !isEditable.value || addressLocked.value)
const addressChanged = computed(() => normalizeBase(props.draft.base_url) !== normalizeBase(props.connection.base_url))
const addressBlocked = computed(() => addressChanged.value && (addressLockedByUsage.value || addressLockedByKey.value))
const fieldsDisabled = computed(() => !isEditable.value || !!props.saving || !!props.loading ||
  keyEditing.value || keyBusy.value || checking.value)
const previewUrl = computed(() => {
  const base = normalizeBase(props.draft.base_url)
  return base ? `${base}/models` : '—'
})
const nameValid = computed(() => {
  const name = props.draft.display_name.trim()
  return name.length > 0 && Array.from(name).length <= 100
})
const baseValid = computed(() => props.draft.base_url.trim().length > 0)
const canSave = computed(() => isEditable.value && !!props.dirty && !props.saving && !props.loading &&
  !keyEditing.value && !keyBusy.value && !checking.value &&
  nameValid.value && baseValid.value && !addressBlocked.value)
const connectionOccupied = computed(() =>
  legacyModels.value.length > 0 ||
  models.value.some(model =>
    model.usage.libraries > 0 ||
    model.usage.default_for.length > 0 ||
    model.locked_fields.length > 0))
const canDelete = computed(() =>
  isEditable.value && props.connection.scope === 'workspace' && !connectionOccupied.value)

function formatTime(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  return date.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
}

const keyStatus = computed(() => {
  const updated = formatTime(props.connection.key_set_at)
  return `${props.connection.key_configured ? copy.keyConfigured : copy.keyMissing}${updated ? copy.keyUpdatedAt(updated) : ''}`
})
const headerMeta = computed(() => [
  scopeLabel.value,
  copy.modelCount(totalModelCount.value),
  props.connection.last_fetch_at ? copy.lastFetch(formatTime(props.connection.last_fetch_at) || props.connection.last_fetch_at) : '',
].filter(Boolean).join(' · '))

function modelFor(id: string): ConnectionModel | LegacyModel | undefined {
  return models.value.find(model => model.id === id) || legacyModels.value.find(model => model.id === id)
}

function typeLabel(type: string) {
  return copy.labels[type] || copy.legacyType(type)
}

function resultLabel(item: CredentialSyncResultItem) {
  const model = modelFor(item.model_id)
  return ((model && 'display_name' in model ? model.display_name : '') || item.name || model?.name || item.model_id).trim()
}

function resultMeta(item: CredentialSyncResultItem) {
  const model = modelFor(item.model_id)
  if (!model) return ''
  const display = resultLabel(item)
  return [typeLabel(model.type), model.name !== display ? model.name : ''].filter(Boolean).join(' · ')
}

const keyEditing = ref(false)
const keyEntered = ref(false)
const keyBusy = ref(false)
const keyMode = ref<'all' | 'retry'>('all')
const keyNotice = ref('')
const keyOutcome = ref<KeySubmitOutcome | null>(null)
const confirmTargets = ref<CredentialSyncModel[] | null>(null)
const keyInput = ref<HTMLInputElement | null>(null)
let keyController: AbortController | undefined

const localTargets = computed<CredentialSyncModel[]>(() => [
  ...models.value.map(model => ({ id: model.id, name: model.name, display_name: model.display_name || model.name })),
  ...legacyModels.value.map(model => ({ id: model.id, name: model.name, display_name: model.display_name || model.name })),
])
const targetModels = computed(() => confirmTargets.value ?? localTargets.value)
const keySubmitLabel = computed(() => {
  if (keyMode.value === 'retry') return copy.keyRetry
  return targetModels.value.length ? copy.keySubmit : copy.keySave
})

const results = computed<CredentialSyncResultItem[]>(() =>
  keyOutcome.value ? keyOutcome.value.results : props.syncResults)
const checks = computed(() => keyOutcome.value?.checks ?? {})
const failedSyncItems = computed(() => results.value.filter(item => !item.ok))
const failedCheckIds = computed(() => results.value
  .filter(item => {
    if (!item.ok) return false
    const state = checks.value[item.model_id]?.state
    return state === 'failed' || state === 'error' || state === 'skipped'
  })
  .map(item => item.model_id))
const syncSummary = computed(() => results.value.length
  ? copy.syncSummary(results.value.filter(item => item.ok).length, failedSyncItems.value.length)
  : '')
const vectorWarnings = computed(() => {
  const warnings: string[] = []
  for (const item of results.value) {
    if (!item.ok) continue
    const check = checks.value[item.model_id]
    if (!check || check.state === 'passed' || check.state === 'skipped') continue
    const model = models.value.find(entry => entry.id === item.model_id)
    if (model?.type !== 'Embedding') continue
    const name = (model.display_name || model.name).trim()
    const libraries = model.usage?.libraries ?? 0
    warnings.push(libraries > 0 ? copy.vectorUnavailable(name, libraries) : copy.vectorUnavailableNoLibraries(name))
  }
  return warnings
})
const modelsDisabled = computed(() => !isEditable.value || !!props.dirty || !!props.saving || !!props.loading ||
  keyEditing.value || keyBusy.value || checking.value)

function checkLabel(item: CredentialSyncResultItem) {
  if (!item.ok) return ''
  const model = models.value.find(entry => entry.id === item.model_id)
  if (!model) return legacyModels.value.some(entry => entry.id === item.model_id) ? copy.checkLegacy : ''
  if (model.type === 'VLLM') return copy.checkVllm
  const state = checks.value[item.model_id]
  if (!state) return ''
  if (state.state === 'passed') return copy.checkPassed(state.latency_ms ?? 0)
  if (state.state === 'failed') return copy.checkFailed
  if (state.state === 'error') return copy.checkError
  return copy.checkSkipped
}

function checkTone(item: CredentialSyncResultItem) {
  const state = checks.value[item.model_id]?.state
  if (state === 'passed') return 'is-ok'
  if (state === 'failed' || state === 'error') return 'is-bad'
  return 'is-muted'
}

function clearKeyInput() {
  if (keyInput.value) keyInput.value.value = ''
  keyEntered.value = false
}

function focusKeyInput() {
  void nextTick(() => keyInput.value?.focus())
}

function onKeyInput(event: Event) {
  const target = event.target as HTMLInputElement | null
  keyEntered.value = !!target?.value.trim()
}

function startKeyChange() {
  if (!isEditable.value || props.dirty || keyBusy.value || props.saving || props.loading) return
  keyEditing.value = true
  keyMode.value = 'all'
  confirmTargets.value = null
  keyNotice.value = ''
  clearKeyInput()
  focusKeyInput()
}

function retryFailedSync() {
  if (!failedSyncItems.value.length || props.dirty || keyBusy.value || props.saving || props.loading) return
  keyMode.value = 'retry'
  confirmTargets.value = failedSyncItems.value.map(item => ({
    id: item.model_id,
    name: modelFor(item.model_id)?.name || item.name || item.model_id,
    display_name: resultLabel(item),
  }))
  keyEditing.value = true
  keyNotice.value = ''
  clearKeyInput()
  focusKeyInput()
}

function cancelKeyEditor() {
  if (keyBusy.value) return
  clearKeyInput()
  keyEditing.value = false
  keyNotice.value = ''
  keyMode.value = 'all'
  confirmTargets.value = null
}

async function submitKey() {
  if (props.dirty) {
    clearKeyInput()
    keyNotice.value = copy.saveDraftFirst
    return
  }
  const apiKey = keyInput.value?.value.trim() ?? ''
  clearKeyInput()
  if (!apiKey || keyBusy.value || props.saving || props.loading) return
  keyBusy.value = true
  keyNotice.value = ''
  keyController?.abort()
  const controller = new AbortController()
  keyController = controller
  const mode = keyMode.value
  try {
    const outcome = await props.submitKey(apiKey, targetModels.value.map(item => item.id), controller.signal)
    if (controller.signal.aborted || outcome.status === 'stale') return
    if (outcome.status === 'confirmation') {
      const targets = outcome.targets?.length
        ? outcome.targets
        : props.credentialTargets.length ? props.credentialTargets : targetModels.value
      confirmTargets.value = targets.map(item => ({
        id: item.id,
        name: item.name,
        display_name: item.display_name || item.name,
      }))
      keyMode.value = 'all'
      keyNotice.value = copy.keyConfirmAgain
      focusKeyInput()
      return
    }
    if (outcome.status === 'failed') {
      keyNotice.value = outcome.message || copy.keyFailed
      if (mode === 'retry') {
        keyMode.value = 'all'
        confirmTargets.value = null
      }
      focusKeyInput()
      return
    }
    keyOutcome.value = outcome
    keyEditing.value = false
    keyMode.value = 'all'
    confirmTargets.value = null
  } catch {
    if (!controller.signal.aborted) keyNotice.value = copy.keyFailed
  } finally {
    if (keyInput.value) keyInput.value.value = ''
    if (keyController === controller) {
      keyController = undefined
      if (!controller.signal.aborted) keyBusy.value = false
    }
  }
}

async function retryFailedChecks() {
  const ids = failedCheckIds.value.slice()
  if (!ids.length || keyBusy.value || props.saving || props.loading) return
  keyBusy.value = true
  keyNotice.value = ''
  keyController?.abort()
  const controller = new AbortController()
  keyController = controller
  try {
    const next = await props.retryChecks(ids, controller.signal)
    if (!controller.signal.aborted && keyOutcome.value) {
      keyOutcome.value = { ...keyOutcome.value, checks: { ...keyOutcome.value.checks, ...next } }
    }
  } catch {
    if (!controller.signal.aborted) keyNotice.value = copy.checkRequestFailed
  } finally {
    if (keyController === controller) {
      keyController = undefined
      if (!controller.signal.aborted) keyBusy.value = false
    }
  }
}

const checking = ref(false)
const checkResult = ref<CheckOutcome | null>(null)
let checkController: AbortController | undefined
const hasCheckableModel = computed(() => models.value.some(model =>
  model.status === 'active' &&
  (model.type === 'KnowledgeQA' || model.type === 'Embedding' || model.type === 'Rerank')))
const canDiscover = computed(() =>
  isEditable.value && props.connection.key_configured && !!props.connection.base_url.trim())
const canCheck = computed(() => !props.loading && !props.saving && !keyBusy.value &&
  (hasCheckableModel.value || canDiscover.value))

async function runConnectionCheck() {
  if (!canCheck.value || checking.value) return
  checking.value = true
  checkResult.value = null
  checkController?.abort()
  const controller = new AbortController()
  checkController = controller
  try {
    const outcome = await props.checkConnection(controller.signal)
    if (!controller.signal.aborted && outcome.message) checkResult.value = outcome
  } catch {
    if (!controller.signal.aborted) checkResult.value = { ok: false, message: copy.checkRequestFailed }
  } finally {
    if (checkController === controller) {
      checkController = undefined
      if (!controller.signal.aborted) checking.value = false
    }
  }
}

function submitDetails() {
  if (canSave.value) emit('save')
}

function toggleEnabled(value: unknown) {
  if (!isEditable.value || props.saving || props.loading) return
  emit('toggle', value === true)
}

function createNewConnection() {
  emit('new-connection', {
    provider: props.connection.provider,
    display_name: props.connection.display_name,
    base_url: props.connection.base_url,
  })
}

function handleModelsRefresh() {
  emit('refresh', props.connection.id)
}

watch(() => props.connection.editable, editable => {
  if (!editable) cancelKeyEditor()
})

watch(() => props.connection.id, () => {
  keyController?.abort()
  checkController?.abort()
  keyOutcome.value = null
  checkResult.value = null
  keyEditing.value = false
  keyBusy.value = false
  checking.value = false
  clearKeyInput()
})

onBeforeUnmount(() => {
  keyController?.abort()
  checkController?.abort()
  clearKeyInput()
})
</script>

<template>
  <article class="provider-detail">
    <header class="detail-head">
      <div class="detail-identity">
        <BankModelIcon :provider="connection.provider" :size="28" />
        <div class="detail-identity__text">
          <h3>{{ connection.display_name.trim() || connection.provider }}</h3>
          <p>{{ headerMeta }}</p>
        </div>
      </div>
      <div class="detail-toggle">
        <span>{{ connection.enabled ? copy.enabled : copy.disabled }}</span>
        <t-switch :value="connection.enabled" :loading="saving" :disabled="!isEditable || saving || loading"
          :aria-label="copy.toggleLabel(connection.display_name || connection.provider, connection.enabled)"
          @change="toggleEnabled" />
      </div>
    </header>

    <p v-if="!isEditable" class="notice">{{ copy.readonly }}</p>
    <p v-else-if="connection.scope === 'bank'" class="muted detail-bank-note">{{ copy.bankNotice }}</p>

    <form class="detail-form" @submit.prevent="submitDetails">
      <label class="field">
        <span>{{ copy.lastName }}</span>
        <input v-model="draft.display_name" type="text" maxlength="100" autocomplete="off"
          :placeholder="copy.namePlaceholder" :disabled="fieldsDisabled" />
        <small v-if="!nameValid" class="field-error">{{ copy.nameInvalid }}</small>
      </label>
      <label class="field">
        <span>{{ copy.baseUrl }}</span>
        <input v-model="draft.base_url" type="url" inputmode="url" spellcheck="false" autocomplete="off"
          :placeholder="copy.baseUrlPlaceholder" :disabled="fieldsDisabled || addressInputDisabled" />
        <small class="field-hint">{{ copy.willRequest(previewUrl) }}</small>
        <small v-if="!baseValid" class="field-error">{{ copy.baseInvalid }}</small>
      </label>
      <p v-if="addressLockedByUsage" class="notice notice--lock">{{ copy.addressVectorLock }}</p>
      <p v-else-if="addressLockedByKey && isEditable" class="notice notice--lock">
        {{ copy.addressKeyLock }}
        <button type="button" class="inline-action" @click="createNewConnection">{{ copy.newConnection }}</button>
      </p>
      <div v-if="dirty" class="form-actions">
        <t-button theme="default" variant="text" :disabled="saving" @click="emit('reset')">{{ copy.undo }}</t-button>
        <t-button theme="primary" type="submit" :loading="saving" :disabled="!canSave">{{ copy.save }}</t-button>
      </div>
    </form>

    <section class="key-section" aria-labelledby="detail-key-title">
      <div class="key-head">
        <div class="key-status">
          <h4 id="detail-key-title">{{ copy.keyTitle }}</h4>
          <span>{{ keyStatus }}</span>
        </div>
        <div class="key-actions">
          <t-button size="small" variant="outline" theme="default" :loading="checking" :disabled="!canCheck || checking"
            :title="canCheck ? copy.checkButton : copy.checkNeedTarget" @click="runConnectionCheck">
            {{ checking ? copy.checking : copy.checkButton }}
          </t-button>
          <t-button v-if="isEditable" size="small" variant="outline" theme="default"
            :disabled="saving || loading || keyBusy || keyEditing || dirty"
            :title="dirty ? copy.saveDraftFirst : undefined" @click="startKeyChange">
            {{ connection.key_configured ? copy.keyChange : copy.keyConfigure }}
          </t-button>
        </div>
      </div>
      <p v-if="dirty && isEditable" class="muted">{{ copy.saveDraftFirst }}</p>

      <p v-if="checkResult" class="notice" :class="checkResult.ok ? 'is-ok' : 'is-bad'" role="status">
        {{ checkResult.message }}
      </p>
      <p v-if="conflict" class="notice notice--error" role="alert">
        {{ copy.conflictIntro(conflict.total) }}
        <span v-for="library in conflict.libraries.slice(0, 6)" :key="library.id" class="conflict-item">
          {{ library.name || library.id }}（{{ copy.documents(library.documents) }}）
        </span>
        <span v-if="copy.conflictMore(Math.min(6, conflict.libraries.length), conflict.total)">
          {{ copy.conflictMore(Math.min(6, conflict.libraries.length), conflict.total) }}
        </span>
      </p>
      <p v-if="error && error !== keyNotice" class="notice notice--error" role="alert">{{ error }}</p>

      <div v-if="keyEditing" class="key-editor">
        <p class="notice">
          {{ keyMode === 'retry' ? copy.keyRetryNotice(targetModels.length)
            : targetModels.length ? copy.keySyncTitle(targetModels.length) : copy.keyNoModels }}
        </p>
        <ul v-if="targetModels.length" class="target-list">
          <li v-for="item in targetModels" :key="item.id">
            {{ item.display_name || item.name }}
            <small v-if="modelFor(item.id)">{{ typeLabel(modelFor(item.id)!.type) }}</small>
          </li>
        </ul>
        <form class="key-form" @submit.prevent="submitKey">
          <input ref="keyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
            :placeholder="copy.keyPlaceholder" :aria-label="copy.keyPlaceholder" :disabled="keyBusy" @input="onKeyInput" />
          <t-button type="submit" theme="primary" :loading="keyBusy" :disabled="!keyEntered || keyBusy || saving || loading">
            {{ keySubmitLabel }}
          </t-button>
          <t-button theme="default" variant="text" :disabled="keyBusy" @click="cancelKeyEditor">{{ copy.cancel }}</t-button>
        </form>
        <p v-if="keyNotice" class="notice notice--error" role="alert">{{ keyNotice }}</p>
      </div>

      <div v-if="results.length || keyOutcome?.status === 'done'" class="sync-results" role="status">
        <div class="sync-head">
          <h4>{{ copy.keyResultTitle }}</h4>
          <span v-if="syncSummary">{{ syncSummary }}</span>
        </div>
        <p v-if="!results.length" class="muted">{{ copy.keySaved }}</p>
        <ul v-else class="result-list">
          <li v-for="item in results" :key="item.model_id">
            <div class="result-name">
              <strong>{{ resultLabel(item) }}</strong>
              <small v-if="resultMeta(item)">{{ resultMeta(item) }}</small>
            </div>
            <div class="result-state">
              <span :class="item.ok ? 'is-ok' : 'is-bad'">{{ item.ok ? copy.synced : copy.syncFailed }}</span>
              <small v-if="!item.ok" class="is-bad">{{ item.error || copy.syncFailed }}</small>
              <small v-else-if="checkLabel(item)" :class="checkTone(item)">{{ checkLabel(item) }}</small>
            </div>
          </li>
        </ul>
        <div v-if="vectorWarnings.length" class="notice notice--error" role="alert">
          <p v-for="warning in vectorWarnings" :key="warning">{{ warning }}</p>
        </div>
        <div v-if="failedSyncItems.length || failedCheckIds.length" class="result-actions">
          <t-button v-if="failedSyncItems.length" size="small" variant="outline" theme="default"
            :disabled="keyBusy || saving || loading || dirty" :title="dirty ? copy.saveDraftFirst : undefined"
            @click="retryFailedSync">
            {{ copy.retrySync(failedSyncItems.length) }}
          </t-button>
          <t-button v-if="failedCheckIds.length" size="small" variant="outline" theme="default"
            :loading="keyBusy" :disabled="keyBusy || saving || loading" @click="retryFailedChecks">
            {{ copy.retryCheck(failedCheckIds.length) }}
          </t-button>
        </div>
        <p v-if="keyNotice" class="notice notice--error" role="alert">{{ keyNotice }}</p>
      </div>
    </section>

    <section v-if="legacyModels.length" class="legacy-section">
      <h4>{{ copy.legacyTitle }}</h4>
      <p class="muted">{{ copy.legacyHint }}</p>
      <ul class="legacy-list">
        <li v-for="model in legacyModels" :key="model.id">
          <span>
            <strong>{{ model.display_name || model.name }}</strong>
            <small>{{ copy.legacyType(model.type) }} · {{ model.name }}</small>
          </span>
          <em>{{ copy.readonlyTag }}</em>
        </li>
      </ul>
    </section>

    <section class="connection-models" aria-label="连接模型">
      <ProviderModelList :key="connection.id" :connection="connection" :model-id="modelId"
        :disabled="modelsDisabled" @refresh="handleModelsRefresh" />
    </section>

    <footer v-if="isEditable && connection.scope === 'workspace'" class="danger-zone">
      <p v-if="!canDelete" class="muted">{{ copy.occupiedDeleteHint }}</p>
      <template v-else>
        <p class="muted">{{ copy.deleteHint }}</p>
        <t-popconfirm :popup-props="{ attach: 'body', zIndex: 2300 }"
          :content="copy.deleteConfirm(connection.display_name, totalModelCount)"
          :confirm-btn="{ content: copy.deleteConfirmAction, theme: 'danger' }"
          :cancel-btn="{ content: copy.cancel }" placement="bottom-right" @confirm="emit('delete')">
          <t-button class="delete-connection" variant="text" theme="danger" :loading="deleting"
            :disabled="saving || loading || deleting">{{ copy.deleteButton }}</t-button>
        </t-popconfirm>
      </template>
    </footer>
  </article>
</template>

<style scoped>
.provider-detail {
  display: grid;
  gap: var(--app-space-4);
  box-sizing: border-box;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  overflow: hidden;
  padding: var(--app-space-4);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-bg);
  color: var(--app-ink);
  font-size: var(--app-text-base);
}

.detail-head,
.detail-identity,
.detail-toggle,
.key-head,
.key-actions,
.key-status,
.sync-head,
.form-actions,
.result-actions,
.result-state {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
}

.detail-head {
  justify-content: space-between;
  flex-wrap: wrap;
  min-width: 0;
}

.detail-identity {
  min-width: 0;
  gap: var(--app-space-3);
}

.detail-identity__text {
  min-width: 0;
}

.detail-identity h3 {
  margin: 0;
  overflow-wrap: anywhere;
  font-family: var(--app-font-serif);
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.detail-identity p {
  margin: 2px 0 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
}

.detail-toggle {
  flex: none;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.detail-bank-note {
  margin: -4px 0 0;
}

.detail-form,
.key-section,
.sync-results,
.legacy-section {
  display: grid;
  gap: var(--app-space-3);
  min-width: 0;
}

.detail-form {
  padding-bottom: var(--app-space-4);
  border-bottom: 1px solid var(--app-line);
}

.field {
  display: grid;
  gap: 6px;
  min-width: 0;
}

.field > span,
.key-status h4,
.sync-head h4,
.legacy-section h4 {
  margin: 0;
  color: var(--app-ink);
  font-size: var(--app-text-base);
  font-weight: 600;
}

.field input,
.key-form input {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 36px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink);
  font: inherit;
}

.field input:disabled,
.key-form input:disabled {
  opacity: .65;
  cursor: not-allowed;
}

.field input:focus-visible,
.key-form input:focus-visible,
.inline-action:focus-visible {
  outline: 2px solid var(--app-ink);
  outline-offset: 2px;
}

.field-hint,
.muted,
.result-name small,
.result-state small {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
}

.field-hint {
  overflow-wrap: anywhere;
}

.field-error,
.is-bad {
  color: var(--app-status-danger);
  font-size: var(--app-text-sm);
}

.is-ok {
  color: var(--app-status-ok);
}

.is-muted {
  color: var(--app-ink-2);
}

.notice {
  margin: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.6;
  overflow-wrap: anywhere;
}

.notice--lock {
  border-color: var(--app-line-strong);
  color: var(--app-ink);
}

.notice--error {
  border-color: color-mix(in srgb, var(--app-status-danger) 35%, var(--app-line));
  color: var(--app-status-danger);
}

.notice.is-ok {
  border-color: color-mix(in srgb, var(--app-status-ok) 35%, var(--app-line));
  color: var(--app-status-ok);
}

.notice.is-bad {
  border-color: color-mix(in srgb, var(--app-status-danger) 35%, var(--app-line));
}

.notice p {
  margin: 0;
}

.inline-action {
  padding: 0;
  border: 0;
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  text-decoration: underline;
  cursor: pointer;
}

.form-actions,
.result-actions {
  justify-content: flex-end;
  flex-wrap: wrap;
}

.key-section {
  padding-bottom: var(--app-space-4);
  border-bottom: 1px solid var(--app-line);
}

.key-head {
  justify-content: space-between;
  align-items: flex-start;
  flex-wrap: wrap;
}

.key-status {
  align-items: baseline;
  flex-wrap: wrap;
}

.key-status span {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.key-actions {
  flex-wrap: wrap;
}

.conflict-item {
  display: inline-block;
  margin-right: var(--app-space-2);
  color: var(--app-ink);
}

.key-editor,
.sync-results {
  display: grid;
  gap: var(--app-space-2);
}

.target-list,
.result-list,
.legacy-list {
  margin: 0;
  padding: 0;
  list-style: none;
}

.target-list {
  max-height: 168px;
  overflow-y: auto;
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
}

.target-list li {
  display: flex;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding: 6px var(--app-space-3);
  font-size: var(--app-text-sm);
}

.target-list li + li,
.result-list li + li,
.legacy-list li + li {
  border-top: 1px solid var(--app-line);
}

.target-list small {
  flex: none;
  color: var(--app-ink-2);
}

.key-form {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
}

.key-form input {
  flex: 1 1 200px;
}

.sync-head {
  justify-content: space-between;
  flex-wrap: wrap;
}

.sync-head span {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.result-list {
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  overflow: hidden;
}

.result-list li {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-3);
  padding: var(--app-space-2) var(--app-space-3);
}

.result-name {
  min-width: 0;
  display: grid;
  gap: 2px;
}

.result-name strong {
  font-size: var(--app-text-base);
  font-weight: 500;
  overflow-wrap: anywhere;
}

.result-state {
  flex: none;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  text-align: right;
  font-size: var(--app-text-sm);
}

.legacy-list {
  display: grid;
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
}

.legacy-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-2);
  padding: var(--app-space-2) var(--app-space-3);
}

.legacy-list span {
  min-width: 0;
  display: grid;
  gap: 2px;
}

.legacy-list strong {
  font-weight: 500;
  overflow-wrap: anywhere;
}

.legacy-list small {
  overflow-wrap: anywhere;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.legacy-list em {
  flex: none;
  padding: 1px 6px;
  border-radius: var(--app-radius-sm);
  background: var(--app-surface);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-style: normal;
}

.connection-models {
  min-width: 0;
}

.danger-zone {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  flex-wrap: wrap;
  padding-top: var(--app-space-3);
  border-top: 1px solid var(--app-line);
}

.danger-zone p {
  margin: 0;
}

.delete-connection {
  color: var(--app-status-danger);
}

@container (max-width: 560px) {
  .provider-detail {
    padding: var(--app-space-3);
  }

  .result-list li {
    flex-direction: column;
    gap: var(--app-space-1);
  }

  .result-state {
    align-items: flex-start;
    text-align: left;
  }

  .key-actions .t-button,
  .form-actions .t-button,
  .result-actions .t-button,
  .key-form .t-button {
    min-height: 44px;
  }
}

@media (max-width: 720px) {
  .field input,
  .key-form input {
    min-height: 44px;
  }
}
</style>
