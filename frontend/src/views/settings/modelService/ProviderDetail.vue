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
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import BankModelIcon from '@/components/BankModelIcon.vue'
import type {
  Connection,
  ConnectionModel,
  CredentialSyncModel,
  CredentialSyncResultItem,
  InUseConflict,
} from '@/api/bankModelService'
import ProviderModelList from './ProviderModelList.vue'
import ModelTypeBadge from './ModelTypeBadge.vue'

type DetailConnection = Connection & { legacyModels?: LegacyModel[] }
type Draft = { display_name: string; base_url: string }

const props = withDefaults(defineProps<{
  connection: DetailConnection
  displayLabel?: string
  modelId?: string
  draft: Draft
  dirty?: boolean
  defaultsDirty?: boolean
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
  defaultsDirty: false,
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

const { t } = useI18n()

const normalizeBase = (value: string) => value.trim().replace(/\/+$/, '')

const models = computed(() => props.connection.models || [])
const legacyModels = computed(() => props.connection.legacyModels || [])
const totalModelCount = computed(() => models.value.length + legacyModels.value.length)
const isEditable = computed(() => props.connection.editable)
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
  isEditable.value && props.connection.deletable === true && !connectionOccupied.value)

function formatTime(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return ''
  return date.toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
}

const keyStatus = computed(() => {
  const updated = formatTime(props.connection.key_set_at)
  if (!props.connection.key_configured) return t('bankAdmin.modelService.providerDetail.keyMissing')
  return updated
    ? t('bankAdmin.modelService.providerDetail.keyConfiguredAt', { time: updated })
    : t('bankAdmin.modelService.providerDetail.keyConfigured')
})
const headerMeta = computed(() => [
  t('bankAdmin.modelService.common.modelCount', { count: totalModelCount.value }),
  props.connection.last_fetch_at
    ? t('bankAdmin.modelService.providerDetail.lastFetch', {
      time: formatTime(props.connection.last_fetch_at) || props.connection.last_fetch_at,
    })
    : '',
].filter(Boolean).join(' · '))

const modelsById = computed(() => {
  const byId = new Map<string, ConnectionModel | LegacyModel>()
  for (const model of legacyModels.value) byId.set(model.id, model)
  for (const model of models.value) byId.set(model.id, model)
  return byId
})

function legacyTypeLabel(type: string) {
  if (type === 'ASR') return t('bankAdmin.modelService.providerDetail.legacyTypeAsr')
  return type || t('bankAdmin.modelService.providerDetail.legacyTypeUnknown')
}

function resultLabel(item: CredentialSyncResultItem) {
  const model = modelsById.value.get(item.model_id)
  return ((model && 'display_name' in model ? model.display_name : '') || item.name || model?.name || item.model_id).trim()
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
const targetRows = computed(() => targetModels.value.map(item => ({
  item, model: modelsById.value.get(item.id),
})))
const keySubmitLabel = computed(() => {
  if (keyMode.value === 'retry') return t('bankAdmin.modelService.providerDetail.keyRetry')
  return targetModels.value.length
    ? t('bankAdmin.modelService.providerDetail.keySubmit')
    : t('bankAdmin.modelService.providerDetail.keySave')
})

const results = computed<CredentialSyncResultItem[]>(() =>
  keyOutcome.value ? keyOutcome.value.results : props.syncResults)
const resultRows = computed(() => results.value.map(item => ({
  item, model: modelsById.value.get(item.model_id), label: resultLabel(item),
})))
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
  ? failedSyncItems.value.length
    ? t('bankAdmin.modelService.providerDetail.syncSummaryFailed', {
      ok: results.value.filter(item => item.ok).length,
      failed: failedSyncItems.value.length,
    })
    : t('bankAdmin.modelService.providerDetail.syncSummary', {
      ok: results.value.filter(item => item.ok).length,
    })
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
    warnings.push(libraries > 0
      ? t('bankAdmin.modelService.providerDetail.vectorUnavailable', { name, count: libraries })
      : t('bankAdmin.modelService.providerDetail.vectorUnavailableNoLibraries', { name }))
  }
  return warnings
})
const modelsDisabled = computed(() => !isEditable.value || !!props.dirty || !!props.saving || !!props.loading ||
  keyEditing.value || keyBusy.value || checking.value)

function checkLabel(item: CredentialSyncResultItem) {
  if (!item.ok) return ''
  const model = models.value.find(entry => entry.id === item.model_id)
  if (!model) {
    return legacyModels.value.some(entry => entry.id === item.model_id)
      ? t('bankAdmin.modelService.providerDetail.checkLegacy')
      : ''
  }
  const state = checks.value[item.model_id]
  if (!state) return ''
  if (state.state === 'passed') {
    return t('bankAdmin.modelService.providerDetail.checkPassed', { ms: state.latency_ms ?? 0 })
  }
  if (state.state === 'failed') return t('bankAdmin.modelService.providerDetail.checkFailed')
  if (state.state === 'error') return t('bankAdmin.modelService.providerDetail.checkError')
  return t('bankAdmin.modelService.providerDetail.checkSkipped')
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
    name: modelsById.value.get(item.model_id)?.name || item.name || item.model_id,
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

// Expose only editor flags, never the value of the password field.
defineExpose({ keyEditing, keyBusy, cancelKeyEditor })

async function submitKey() {
  if (props.dirty) {
    clearKeyInput()
    keyNotice.value = t('bankAdmin.modelService.common.saveDraftFirst')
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
      keyNotice.value = t('bankAdmin.modelService.providerDetail.keyConfirmAgain')
      focusKeyInput()
      return
    }
    if (outcome.status === 'failed') {
      keyNotice.value = outcome.message || t('bankAdmin.modelService.providerDetail.keyFailed')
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
    if (!controller.signal.aborted) keyNotice.value = t('bankAdmin.modelService.providerDetail.keyFailed')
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
    if (!controller.signal.aborted) {
      keyNotice.value = t('bankAdmin.modelService.common.checkRequestFailed')
    }
  } finally {
    if (keyController === controller) {
      keyController = undefined
      if (!controller.signal.aborted) keyBusy.value = false
    }
  }
}

const checking = ref(false)
let checkController: AbortController | undefined
let checkMessage: ReturnType<typeof MessagePlugin.success> | undefined
const hasCheckableModel = computed(() => models.value.some(model => model.status === 'active'))
const canDiscover = computed(() =>
  isEditable.value && props.connection.key_configured && !!props.connection.base_url.trim())
const canCheck = computed(() => !props.loading && !props.saving && !keyBusy.value &&
  (hasCheckableModel.value || canDiscover.value))

function dismissCheckMessage() {
  if (!checkMessage) return
  MessagePlugin.close(checkMessage)
  checkMessage = undefined
}

async function runConnectionCheck() {
  if (!canCheck.value || checking.value) return
  const connectionId = props.connection.id
  checking.value = true
  dismissCheckMessage()
  checkController?.abort()
  const controller = new AbortController()
  checkController = controller
  try {
    const outcome = await props.checkConnection(controller.signal)
    if (controller.signal.aborted || props.connection.id !== connectionId || !outcome.message) return
    checkMessage = outcome.ok
      ? MessagePlugin.success(outcome.message)
      : MessagePlugin.error(outcome.message)
  } catch {
    if (!controller.signal.aborted && props.connection.id === connectionId) {
      checkMessage = MessagePlugin.error(t('bankAdmin.modelService.common.checkRequestFailed'))
    }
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

function toggleLabel(name: string, enabled: boolean) {
  return enabled
    ? t('bankAdmin.modelService.common.disableNamed', { name })
    : t('bankAdmin.modelService.common.enableNamed', { name })
}

function conflictMoreText(shown: number, total: number) {
  return total > shown
    ? t('bankAdmin.modelService.providerDetail.conflictMore', { count: total - shown })
    : ''
}

function deleteConfirmText(name: string, count: number) {
  return count > 0
    ? t('bankAdmin.modelService.providerDetail.deleteConfirmModels', { name, count })
    : t('bankAdmin.modelService.providerDetail.deleteConfirm', { name })
}

watch(() => props.connection.editable, editable => {
  if (!editable) cancelKeyEditor()
})

watch(() => props.connection.id, () => {
  keyController?.abort()
  checkController?.abort()
  checkController = undefined
  keyOutcome.value = null
  keyEditing.value = false
  keyBusy.value = false
  checking.value = false
  dismissCheckMessage()
  clearKeyInput()
})

onBeforeUnmount(() => {
  keyController?.abort()
  checkController?.abort()
  checkController = undefined
  dismissCheckMessage()
  clearKeyInput()
})
</script>

<template>
  <article class="provider-detail">
    <header class="detail-head">
      <div class="detail-identity">
        <BankModelIcon :provider="connection.provider" :size="28" />
        <div class="detail-identity__text">
          <div class="detail-identity__title">
            <h3>{{ displayLabel || connection.display_name.trim() || connection.provider }}</h3>
            <span class="detail-meta">{{ headerMeta }}</span>
          </div>
        </div>
      </div>
      <div class="detail-toggle">
        <span>{{ connection.enabled
          ? $t('bankAdmin.modelService.providerDetail.enabled')
          : $t('bankAdmin.modelService.providerDetail.disabled') }}</span>
        <t-switch role="switch" :aria-checked="connection.enabled"
                :aria-disabled="!isEditable || !!saving || !!loading" :tabindex="!isEditable || !!saving || !!loading ? -1 : 0"
                :value="connection.enabled" :loading="saving" :disabled="!isEditable || saving || loading"
          :aria-label="toggleLabel(displayLabel || connection.display_name || connection.provider, connection.enabled)"
          @change="toggleEnabled" />
      </div>
    </header>

    <p v-if="!isEditable" class="notice">{{ $t('bankAdmin.modelService.providerDetail.readonly') }}</p>

    <form class="detail-form" @submit.prevent="submitDetails">
      <label class="field">
        <span class="field-copy">{{ $t('bankAdmin.modelService.providerDetail.connectionName') }}
          <small>{{ $t('bankAdmin.modelService.providerDetail.connectionHint') }}</small>
        </span>
        <input v-model="draft.display_name" type="text" maxlength="100" autocomplete="off"
          :placeholder="$t('bankAdmin.modelService.common.namePlaceholder')" :disabled="fieldsDisabled" />
        <small v-if="!nameValid" class="field-error">
          {{ $t('bankAdmin.modelService.providerDetail.nameInvalid') }}
        </small>
      </label>
      <div v-if="addressInputDisabled" class="field">
        <span class="field-copy">{{ $t('bankAdmin.modelService.common.apiBaseUrl') }}
          <small>{{ addressLockedByUsage
            ? $t('bankAdmin.modelService.providerDetail.addressVectorLock')
            : addressLockedByKey && isEditable
              ? $t('bankAdmin.modelService.providerDetail.addressKeyLock')
              : $t('bankAdmin.modelService.providerDetail.addressReadonly') }}</small>
        </span>
        <div class="notice notice--lock">
          <KxzIcon name="lock-on" size="16px" aria-hidden="true" />
          <strong :title="draft.base_url">{{ draft.base_url || '—' }}</strong>
          <t-button v-if="!addressLockedByUsage && addressLockedByKey && isEditable"
            class="lock-action" size="small" variant="text" theme="default"
            :disabled="dirty || keyEditing || saving || keyBusy" @click="createNewConnection">
            {{ $t('bankAdmin.modelService.providerDetail.newConnection') }}
          </t-button>
        </div>
      </div>
      <label v-else class="field">
        <span class="field-copy">{{ $t('bankAdmin.modelService.common.apiBaseUrl') }}
          <small>{{ $t('bankAdmin.modelService.providerDetail.addressHint') }}</small>
        </span>
        <input v-model="draft.base_url" type="url" inputmode="url" spellcheck="false" autocomplete="off"
          :placeholder="$t('bankAdmin.modelService.common.baseUrlPlaceholder')" :disabled="fieldsDisabled" />
        <small v-if="previewUrl" class="field-hint">
          {{ $t('bankAdmin.modelService.common.willRequest', { url: previewUrl }) }}
        </small>
        <small v-if="!baseValid" class="field-error">
          {{ $t('bankAdmin.modelService.common.baseRequired') }}
        </small>
      </label>
      <div v-if="dirty" class="form-actions">
        <t-button theme="default" variant="text" :disabled="saving" @click="emit('reset')">
          {{ $t('bankAdmin.modelService.common.undo') }}
        </t-button>
        <t-button :theme="defaultsDirty ? 'default' : 'primary'" type="submit" :loading="saving" :disabled="!canSave">
          {{ $t('bankAdmin.modelService.providerDetail.save') }}
        </t-button>
      </div>
    </form>

    <section class="key-section" aria-labelledby="detail-key-title">
      <div class="key-head">
        <div class="key-status">
          <h4 id="detail-key-title">{{ $t('bankAdmin.modelService.providerDetail.keyTitle') }}</h4>
          <span>{{ keyStatus }}</span>
        </div>
        <div class="key-actions">
          <t-button variant="outline" theme="default" :loading="checking" :disabled="!canCheck || checking"
            :title="canCheck
              ? $t('bankAdmin.modelService.common.check')
              : $t('bankAdmin.modelService.providerDetail.checkNeedTarget')" @click="runConnectionCheck">
            {{ checking
              ? $t('bankAdmin.modelService.common.checking')
              : $t('bankAdmin.modelService.common.check') }}
          </t-button>
          <t-button v-if="isEditable" variant="outline" theme="default"
            :disabled="saving || loading || keyBusy || keyEditing || dirty"
            :title="dirty ? $t('bankAdmin.modelService.common.saveDraftFirst') : undefined" @click="startKeyChange">
            {{ connection.key_configured
              ? $t('bankAdmin.modelService.providerDetail.keyChange')
              : $t('bankAdmin.modelService.providerDetail.keyConfigure') }}
          </t-button>
        </div>
      </div>
      <p v-if="dirty && isEditable" class="muted">
        {{ $t('bankAdmin.modelService.common.saveDraftFirst') }}
      </p>

      <p v-if="conflict" class="notice notice--error" role="alert">
        {{ $t('bankAdmin.modelService.providerDetail.conflictIntro', { total: conflict.total }) }}
        <span v-for="library in conflict.libraries.slice(0, 6)" :key="library.id" class="conflict-item">
          {{ library.name || library.id }}（{{ $t('bankAdmin.modelService.common.documentsCount', { count: library.documents }) }}）
        </span>
        <span v-if="conflictMoreText(Math.min(6, conflict.libraries.length), conflict.total)">
          {{ conflictMoreText(Math.min(6, conflict.libraries.length), conflict.total) }}
        </span>
      </p>
      <p v-if="error && error !== keyNotice" class="notice notice--error" role="alert">{{ error }}</p>

      <div v-if="keyEditing" class="key-editor">
        <p class="muted">
          <template v-if="keyMode === 'retry'">
            {{ $t('bankAdmin.modelService.providerDetail.keyRetryNotice', { count: targetModels.length }) }}
          </template>
          <template v-else-if="targetModels.length">
            {{ $t('bankAdmin.modelService.providerDetail.keySyncTitle', { count: targetModels.length }) }}
          </template>
          <template v-else>
            {{ $t('bankAdmin.modelService.common.keyPersistenceHint') }}
          </template>
        </p>
        <ul v-if="targetModels.length" class="target-list">
          <li v-for="{ item, model } in targetRows" :key="item.id">
            <BankModelIcon family :provider="connection.provider" :model="item.name" />
            <span>{{ item.display_name || item.name }}</span>
            <ModelTypeBadge v-if="model && 'usage' in model" :type="model.type" />
            <small v-else-if="model">{{ legacyTypeLabel(model.type) }}</small>
          </li>
        </ul>
        <form class="key-form" @submit.prevent="submitKey">
          <input ref="keyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
            :placeholder="$t('bankAdmin.modelService.providerDetail.keyPlaceholder')"
            :aria-label="$t('bankAdmin.modelService.providerDetail.keyPlaceholder')"
            :disabled="keyBusy" @input="onKeyInput" />
          <t-button type="submit" :theme="defaultsDirty ? 'default' : 'primary'" :loading="keyBusy" :disabled="!keyEntered || keyBusy || saving || loading">
            {{ keySubmitLabel }}
          </t-button>
          <t-button theme="default" variant="text" :disabled="keyBusy" @click="cancelKeyEditor">
            {{ $t('bankAdmin.modelService.common.cancel') }}
          </t-button>
        </form>
        <p v-if="keyNotice" class="notice notice--error" role="alert">{{ keyNotice }}</p>
      </div>

      <div v-if="results.length || (keyOutcome?.status === 'done' && !keyEditing)" class="sync-results" role="status">
        <div class="sync-head">
          <h4>{{ $t('bankAdmin.modelService.providerDetail.keyResultTitle') }}</h4>
          <span v-if="syncSummary">{{ syncSummary }}</span>
        </div>
        <p v-if="!results.length" class="muted">
          {{ $t('bankAdmin.modelService.providerDetail.keySaved') }}
        </p>
        <ul v-else class="result-list">
          <li v-for="{ item, model, label } in resultRows" :key="item.model_id">
            <div class="result-name">
              <BankModelIcon family :provider="connection.provider" :model="model?.name || item.name" />
              <strong>{{ label }}</strong>
              <ModelTypeBadge v-if="model && 'usage' in model" :type="model.type" />
              <small v-else-if="model">{{ legacyTypeLabel(model.type) }}</small>
              <small v-if="model && model.name !== label">{{ model.name }}</small>
            </div>
            <div class="result-state">
              <span :class="item.ok ? 'is-ok' : 'is-bad'">{{ item.ok
                ? $t('bankAdmin.modelService.providerDetail.synced')
                : $t('bankAdmin.modelService.providerDetail.syncFailed') }}</span>
              <small v-if="!item.ok" class="is-bad">
                {{ item.error || $t('bankAdmin.modelService.providerDetail.syncFailed') }}
              </small>
              <small v-else-if="checkLabel(item)" :class="checkTone(item)">{{ checkLabel(item) }}</small>
            </div>
          </li>
        </ul>
        <div v-if="vectorWarnings.length" class="notice notice--error" role="alert">
          <p v-for="warning in vectorWarnings" :key="warning">{{ warning }}</p>
        </div>
        <div v-if="failedSyncItems.length || failedCheckIds.length" class="result-actions">
          <t-button v-if="failedSyncItems.length" size="small" variant="outline" theme="default"
            :disabled="keyBusy || saving || loading || dirty"
            :title="dirty ? $t('bankAdmin.modelService.common.saveDraftFirst') : undefined"
            @click="retryFailedSync">
            {{ $t('bankAdmin.modelService.providerDetail.retrySync', { count: failedSyncItems.length }) }}
          </t-button>
          <t-button v-if="failedCheckIds.length" size="small" variant="outline" theme="default"
            :loading="keyBusy" :disabled="keyBusy || saving || loading" @click="retryFailedChecks">
            {{ $t('bankAdmin.modelService.providerDetail.retryCheck', { count: failedCheckIds.length }) }}
          </t-button>
        </div>
        <p v-if="keyNotice && !keyEditing" class="notice notice--error" role="alert">{{ keyNotice }}</p>
      </div>
    </section>

    <section v-if="legacyModels.length" class="legacy-section">
      <h4>{{ $t('bankAdmin.modelService.providerDetail.legacyTitle') }}</h4>
      <p class="muted">{{ $t('bankAdmin.modelService.providerDetail.legacyHint') }}</p>
      <ul class="legacy-list">
        <li v-for="model in legacyModels" :key="model.id">
          <span>
            <strong>{{ model.display_name || model.name }}</strong>
            <small>{{ legacyTypeLabel(model.type) }} · {{ model.name }}</small>
          </span>
          <em>{{ $t('bankAdmin.modelService.providerDetail.readonlyTag') }}</em>
        </li>
      </ul>
    </section>

    <section class="connection-models" :aria-label="$t('bankAdmin.modelService.providerDetail.modelsLabel')">
      <ProviderModelList :key="connection.id" :connection="connection" :model-id="modelId"
        :disabled="modelsDisabled" :secondary-action="defaultsDirty || dirty || keyEditing" @refresh="handleModelsRefresh" />
    </section>

    <footer v-if="isEditable && connection.deletable === true" class="danger-zone">
      <p v-if="!canDelete" class="muted">
        {{ $t('bankAdmin.modelService.providerDetail.occupiedDeleteHint') }}
      </p>
      <template v-else>
        <p class="muted">{{ $t('bankAdmin.modelService.providerDetail.deleteHint') }}</p>
        <t-popconfirm :popup-props="{ attach: 'body', zIndex: 2300 }"
          :content="deleteConfirmText(displayLabel || connection.display_name, totalModelCount)"
          :confirm-btn="{ content: $t('bankAdmin.modelService.providerDetail.deleteButton'), theme: 'danger' }"
          :cancel-btn="{ content: $t('bankAdmin.modelService.common.cancel') }"
          placement="bottom-right" @confirm="emit('delete')">
          <t-button class="delete-connection" variant="text" theme="danger" :loading="deleting"
            :disabled="saving || loading || deleting">
            {{ $t('bankAdmin.modelService.providerDetail.deleteButton') }}
          </t-button>
        </t-popconfirm>
      </template>
    </footer>
  </article>
</template>

<style scoped>
.provider-detail {
  container: provider-detail / inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  gap: 0;
  box-sizing: border-box;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  overflow: visible;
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
  padding-block: var(--app-space-4);
  border-bottom: 1px solid var(--app-line);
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
  font-size: var(--app-text-lg);
  font-weight: 600;
}

.detail-identity__title { display: flex; flex-wrap: wrap; align-items: center; gap: var(--app-space-2); }
.detail-meta {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.detail-toggle {
  flex: none;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
}

.detail-form,
.key-section,
.sync-results,
.legacy-section {
  display: grid;
  gap: var(--app-space-3);
  min-width: 0;
}

.detail-form { gap: 0; }

.field {
  display: grid;
  grid-template-columns: minmax(190px, 34%) minmax(0, 1fr);
  align-items: center;
  gap: var(--app-space-1) var(--app-space-5);
  padding-block: var(--app-space-3);
  border-bottom: 1px solid var(--app-line);
  min-width: 0;
}
.field-copy {
  display: grid;
  gap: 2px;
  line-height: 1.4;
}
.field-copy small,
.key-status span {
  font-weight: 400;
  font-size: var(--app-text-xs);
  color: var(--app-ink-2);
}
.field > small { grid-column: 2; }
.form-actions { padding-top: var(--app-space-3); }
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
.key-form input:focus-visible {
  outline: none;
  border-color: var(--app-focus-border);
  box-shadow: var(--app-field-focus);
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
  display: flex;
  box-sizing: border-box;
  min-height: 36px;
  min-width: 0;
  padding-block: 4px;
  gap: var(--app-space-2);
  align-items: center;
  background: var(--app-sidebar);
  color: var(--app-ink-2);
}
.notice--lock :deep(svg) { flex: none; }
.notice--lock strong {
  min-width: 0;
  font-weight: 400;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.lock-action { flex: none; margin-left: auto; }

.notice--error {
  border-color: var(--app-line-strong);
  color: var(--app-status-danger);
}

.notice p {
  margin: 0;
}

.form-actions,
.result-actions {
  justify-content: flex-end;
  flex-wrap: wrap;
}

.key-section {
  padding-block: var(--app-space-3);
  border-bottom: 1px solid var(--app-line);
}

.key-head {
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2) var(--app-space-3);
}

.key-status {
  display: grid;
  gap: 2px;
  min-width: 0;
  line-height: 1.4;
  overflow-wrap: anywhere;
}
.key-actions {
  flex: none;
  max-width: 100%;
  justify-content: flex-end;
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
  align-items: center;
  flex-wrap: wrap;
  gap: var(--app-space-2);
  padding: 6px var(--app-space-3);
  font-size: var(--app-text-sm);
}

.target-list li + li,
.result-list li + li,
.legacy-list li + li {
  border-top: 1px solid var(--app-line);
}

.target-list span { min-width: 0; overflow-wrap: anywhere; }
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
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  min-width: 0;
  gap: var(--app-space-1) var(--app-space-2);
  overflow-wrap: anywhere;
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
  padding-block: var(--app-space-4);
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

@container provider-detail (max-width: 560px) {
  .field { grid-template-columns: minmax(0, 1fr); }
  .field > small { grid-column: 1; }
  .detail-meta { flex-basis: 100%; }
  .key-actions { margin-left: auto; }
  .result-list li {
    flex-direction: column;
    gap: var(--app-space-1);
  }

  .result-state {
    align-items: flex-start;
    text-align: left;
  }

  .key-actions .t-button,
  .lock-action,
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

.detail-toggle :deep(.t-switch.t-is-checked) {
  background-color: var(--app-ink);
}
</style>
