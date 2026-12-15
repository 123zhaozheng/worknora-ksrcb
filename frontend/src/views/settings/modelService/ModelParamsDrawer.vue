<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import { getModel, putModelCredentials, type ModelConfig } from '@/api/model'
import {
  bankModelService,
  type CandidateCheckInput,
  type Connection,
  type ConnectionModel,
  type ModelCheck,
  type ModelPatchInput,
} from '@/api/bankModelService'
import { validCandidateID } from '../bankModelCandidates'

type ProfileModel = ConnectionModel & { top_p?: number }
type HeaderRow = { id: number; key: string; value: string }
type Snapshot = {
  display_name: string
  name: string
  context_window: number
  max_output_tokens: number
  max_concurrency: number
  supports_vision: boolean
  temperature: number | null
  top_p: number | null
  dimension: number
  spec: unknown
  custom_headers: Record<string, string>
  extra_config: Record<string, string>
}
type Patch = Omit<ModelPatchInput, 'spec'> & { spec?: Record<string, unknown> | null }
type SavedPayload = { id: string; check?: ModelCheck; checkError?: string }

const props = defineProps<{
  connection: Connection
  model: ConnectionModel
  disabled?: boolean
}>()
const emit = defineEmits<{ close: []; saved: [result: SavedPayload] }>()
const { t } = useI18n()

function emptyForm() {
  return {
    display_name: '',
    name: '',
    context_window: '',
    max_output_tokens: '',
    max_concurrency: '',
    supports_vision: false,
    temperature: '',
    top_p: '',
    dimension: 0,
    spec: '',
    custom_headers: [] as HeaderRow[],
    extra_config: [] as HeaderRow[],
  }
}

const form = reactive(emptyForm())
const detail = ref<ModelConfig | null>(null)
const original = ref<Snapshot | null>(null)
const measuredDimensions = reactive<Record<string, number>>({})
const loading = ref(false)
const loadError = ref('')
const formError = ref('')
const saving = ref(false)
const measuring = ref(false)
const credentialSaving = ref(false)
const measurementNote = ref('')
const advancedOpen = ref(false)
const measureKeyInput = ref<HTMLInputElement>()
const apiKeyInput = ref<HTMLInputElement>()
const appSecretInput = ref<HTMLInputElement>()

let rowSeq = 0
let generation = 0
let loadSeq = 0
let lifecycle = new AbortController()

const profileModel = computed(() => props.model as ProfileModel)
const type = computed(() => props.model.type)
const isQA = computed(() => type.value === 'KnowledgeQA')
const isEmbedding = computed(() => type.value === 'Embedding')
const hasContext = computed(() => isQA.value || type.value === 'VLLM')
const hasConcurrency = computed(() => isQA.value || isEmbedding.value || type.value === 'VLLM')
const hasVisionToggle = computed(() => isQA.value || isEmbedding.value)
const usedLibraries = computed(() => props.model.usage.libraries)
const isLockedVector = computed(() => isEmbedding.value &&
  (usedLibraries.value > 0 || props.model.locked_fields.length > 0 || props.model.usage.default_for.includes('embedding')))
const nameLocked = computed(() => props.model.locked_fields.includes('name') || isLockedVector.value)
const dimensionLocked = computed(() => props.model.locked_fields.includes('dimension') || isLockedVector.value)
const specLocked = computed(() => props.model.locked_fields.includes('spec') || isLockedVector.value)
const extraLocked = computed(() => isLockedVector.value)
const lockMessage = computed(() => {
  if (!isLockedVector.value) return ''
  if (usedLibraries.value > 0) return t('modelSettings.service.params.lockLibraries', { count: usedLibraries.value })
  if (props.model.usage.default_for.includes('embedding')) return t('modelSettings.service.params.lockDefault')
  return t('modelSettings.service.params.lockGeneric')
})
const vectorUnavailable = computed(() => isEmbedding.value && usedLibraries.value > 0 && props.model.check?.ok === false)
const controlsDisabled = computed(() => !!props.disabled || !props.connection.editable)
const busy = computed(() => saving.value || measuring.value || credentialSaving.value)
const modelLabel = computed(() => props.model.display_name.trim() || props.model.name)
const description = computed(() => t('modelSettings.service.params.description', {
  connection: props.connection.display_name,
  model: modelLabel.value,
}))
const typeLabel = computed(() => {
  if (type.value === 'KnowledgeQA') return t('modelSettings.service.common.types.qa')
  if (type.value === 'Embedding') return t('modelSettings.service.common.types.embedding')
  if (type.value === 'Rerank') return t('modelSettings.service.common.types.rerank')
  return t('modelSettings.service.common.types.vision')
})
const apiKeyConfigured = computed(() => !!detail.value?.credentials?.api_key?.configured)
const appSecretConfigured = computed(() => !!detail.value?.credentials?.app_secret?.configured)
const apiKeyStatus = computed(() => apiKeyConfigured.value
  ? t('modelSettings.service.params.apiKeyConfigured')
  : t('modelSettings.service.params.apiKeyUnconfigured'))
const appSecretStatus = computed(() => appSecretConfigured.value
  ? t('modelSettings.service.params.appSecretConfigured')
  : t('modelSettings.service.params.appSecretUnconfigured'))
const extraCredentialCount = computed(() => Object.entries(detail.value?.credentials ?? {})
  .filter(([key, value]) => key !== 'api_key' && key !== 'app_secret' && value?.configured).length)
const currentName = computed(() => form.name.trim())
const dimensionStale = computed(() => isEmbedding.value && !nameLocked.value && !!original.value &&
  !Object.prototype.hasOwnProperty.call(measuredDimensions, currentName.value))
const dimensionSummary = computed(() => {
  if (dimensionStale.value) return t('modelSettings.service.params.dimensionStale')
  if (form.dimension > 0) return t('modelSettings.service.common.dimensionValue', { value: form.dimension })
  return t('modelSettings.service.params.notMeasured')
})
const dimensionHint = computed(() => {
  if (dimensionStale.value) return t('modelSettings.service.params.remeasureRequired')
  return t('modelSettings.service.params.dimensionHint')
})

function errorText(reason: unknown, fallback: string, secrets: string[] = []) {
  let text = ''
  if (typeof reason === 'string') text = reason
  else if (reason && typeof reason === 'object') {
    const value = reason as { message?: unknown; error?: unknown }
    if (typeof value.message === 'string') text = value.message
    else if (typeof value.error === 'string') text = value.error
    else if (value.error && typeof value.error === 'object') {
      const nested = (value.error as { message?: unknown }).message
      if (typeof nested === 'string') text = nested
    }
  }
  text = text || fallback
  for (const secret of secrets) {
    const trimmed = secret.trim()
    if (trimmed) text = text.split(trimmed).join('***').split(secret).join('***')
  }
  return text
}
function stable(value: unknown): string {
  if (value === undefined) return 'undefined'
  if (value === null || typeof value !== 'object') return JSON.stringify(value) ?? 'undefined'
  if (Array.isArray(value)) return `[${value.map(stable).join(',')}]`
  const record = value as Record<string, unknown>
  return `{${Object.keys(record).sort().map(key => `${JSON.stringify(key)}:${stable(record[key])}`).join(',')}}`
}
// PostgreSQL REAL returns float32 noise; use its shortest round-trip decimal and keep doubles intact.
function profileNumberText(value?: number): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) return ''
  if (Math.fround(value) !== value) return String(value)
  for (let digits = 1; digits <= 9; digits++) {
    const candidate = value.toPrecision(digits)
    if (Math.fround(Number(candidate)) === value) return String(Number(candidate))
  }
  return String(value)
}
function normalizedMap(map?: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(map ?? {})) {
    const trimmed = key.trim()
    if (trimmed) out[trimmed] = String(value ?? '').trim()
  }
  return out
}
function toRows(map?: Record<string, string>): HeaderRow[] {
  return Object.entries(map ?? {}).map(([key, value]) => ({ id: ++rowSeq, key, value }))
}
function addRow(rows: HeaderRow[]) { rows.push({ id: ++rowSeq, key: '', value: '' }) }
function removeRow(rows: HeaderRow[], index: number) { rows.splice(index, 1) }
function rowsToMap(rows: HeaderRow[], kind: 'headers' | 'extra'): { value?: Record<string, string>; error?: string } {
  const map: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    const value = row.value.trim()
    if (!key && !value) continue
    if (!key) {
      return {
        error: kind === 'headers'
          ? t('modelSettings.service.params.headerKeyRequired')
          : t('modelSettings.service.params.extraKeyRequired'),
      }
    }
    if (Object.prototype.hasOwnProperty.call(map, key)) {
      return {
        error: kind === 'headers'
          ? t('modelSettings.service.params.headerDuplicate', { key })
          : t('modelSettings.service.params.extraDuplicate', { key }),
      }
    }
    map[key] = value
  }
  return { value: map }
}
function validDimension(value: number) {
  return Number.isInteger(value) && value >= 128 && value <= 4096
}
function parseNonNegativeInt(raw: string, field: string): { value?: number; error?: string } {
  const text = raw.trim()
  if (!text) return { value: 0 }
  if (!/^\d+$/.test(text)) return { error: t('modelSettings.service.params.integerError', { field }) }
  const value = Number(text)
  return Number.isSafeInteger(value) && value >= 0
    ? { value }
    : { error: t('modelSettings.service.params.integerError', { field }) }
}
function parseTemperature(): { value?: number | null; error?: string } {
  const text = form.temperature.trim()
  if (!text) return { value: null }
  const value = Number(text)
  return Number.isFinite(value) && value >= 0 && value <= 2
    ? { value }
    : { error: t('modelSettings.service.params.temperatureRange') }
}
function parseTopP(): { value?: number | null; error?: string } {
  const text = form.top_p.trim()
  if (!text) return { value: null }
  const value = Number(text)
  return Number.isFinite(value) && value > 0 && value <= 1
    ? { value }
    : { error: t('modelSettings.service.params.topPRange') }
}
function parseSpec(): { value?: Record<string, unknown> | null; error?: string } {
  const text = form.spec.trim()
  if (!text) return { value: null }
  try {
    const value: unknown = JSON.parse(text)
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
      return { error: t('modelSettings.service.params.specMustBeObject') }
    }
    return { value: value as Record<string, unknown> }
  } catch (reason) {
    return {
      error: t('modelSettings.service.params.specInvalid', { reason: errorText(reason, '') }),
    }
  }
}
function buildPatch(): { patch?: Patch; error?: string } {
  const base = original.value
  if (!base || !detail.value) return { error: t('modelSettings.service.params.detailNotReady') }
  const patch: Patch = {}
  const displayName = form.display_name.trim()
  if (displayName.length > 255) return { error: t('modelSettings.service.common.displayNameTooLong') }
  if (displayName !== base.display_name) patch.display_name = displayName
  if (currentName.value !== base.name) {
    if (nameLocked.value) return { error: t('modelSettings.service.params.remoteIdLocked') }
    if (!validCandidateID(currentName.value)) return { error: t('modelSettings.service.common.invalidModelId') }
    if (isEmbedding.value && dimensionStale.value) return { error: t('modelSettings.service.params.remeasureRequired') }
    patch.name = currentName.value
  }
  if (hasContext.value) {
    const context = parseNonNegativeInt(form.context_window, t('modelSettings.service.params.contextWindow'))
    if (context.error) return { error: context.error }
    if (context.value !== base.context_window) patch.context_window = context.value
    const output = parseNonNegativeInt(form.max_output_tokens, t('modelSettings.service.params.maxOutputTokens'))
    if (output.error) return { error: output.error }
    if (output.value !== base.max_output_tokens) patch.max_output_tokens = output.value
  }
  if (hasConcurrency.value) {
    const concurrency = parseNonNegativeInt(form.max_concurrency, t('modelSettings.service.params.maxConcurrency'))
    if (concurrency.error) return { error: concurrency.error }
    if (concurrency.value !== base.max_concurrency) patch.max_concurrency = concurrency.value
  }
  if (hasVisionToggle.value && form.supports_vision !== base.supports_vision) {
    patch.supports_vision = form.supports_vision
  }
  if (isQA.value) {
    const temperature = parseTemperature()
    if (temperature.error) return { error: temperature.error }
    if (temperature.value !== base.temperature) patch.temperature = temperature.value
    const topP = parseTopP()
    if (topP.error) return { error: topP.error }
    if (topP.value !== base.top_p) patch.top_p = topP.value
  }
  if (isEmbedding.value && form.dimension !== base.dimension) {
    if (dimensionLocked.value) return { error: t('modelSettings.service.params.dimensionLocked') }
    if (!validDimension(form.dimension)) return { error: t('modelSettings.service.params.dimensionRange') }
    patch.dimension = form.dimension
  }
  const spec = parseSpec()
  if (spec.error) return { error: spec.error }
  if (stable(spec.value) !== stable(base.spec)) {
    if (specLocked.value) return { error: t('modelSettings.service.params.specLocked') }
    patch.spec = spec.value ?? null
  }
  const headers = rowsToMap(form.custom_headers, 'headers')
  if (headers.error) return { error: headers.error }
  if (stable(headers.value) !== stable(base.custom_headers)) patch.custom_headers = headers.value
  const extras = rowsToMap(form.extra_config, 'extra')
  if (extras.error) return { error: extras.error }
  if (stable(extras.value) !== stable(base.extra_config)) {
    if (extraLocked.value) return { error: t('modelSettings.service.params.extraLocked') }
    patch.extra_config = extras.value
  }
  return { patch }
}

const patchState = computed(() => buildPatch())
const dirty = computed(() => !!detail.value &&
  (!!patchState.value.error || Object.keys(patchState.value.patch ?? {}).length > 0))
const visibleError = computed(() => formError.value || (dirty.value ? patchState.value.error ?? '' : ''))
const canSave = computed(() => !!detail.value && !loading.value && !busy.value && !controlsDisabled.value &&
  dirty.value && !patchState.value.error)

function hydrate(value: ModelConfig) {
  const params = value.parameters
  const profile = profileModel.value
  const dimension = params.embedding_parameters?.dimension ?? props.model.dimension ?? 0
  const temperature = profileNumberText(profile.temperature)
  const topP = profileNumberText(profile.top_p)
  for (const key of Object.keys(measuredDimensions)) delete measuredDimensions[key]
  form.display_name = (value.display_name ?? '').trim()
  form.name = (value.name ?? props.model.name).trim()
  form.context_window = params.context_window ? String(params.context_window) : ''
  form.max_output_tokens = params.max_output_tokens ? String(params.max_output_tokens) : ''
  form.max_concurrency = params.max_concurrency ? String(params.max_concurrency) : ''
  form.supports_vision = !!params.supports_vision
  form.temperature = temperature
  form.top_p = topP
  form.dimension = dimension
  form.spec = params.spec != null ? JSON.stringify(params.spec, null, 2) : ''
  form.custom_headers = toRows(params.custom_headers)
  form.extra_config = toRows(params.extra_config)
  original.value = {
    display_name: form.display_name,
    name: form.name,
    context_window: params.context_window ?? 0,
    max_output_tokens: params.max_output_tokens ?? 0,
    max_concurrency: params.max_concurrency ?? 0,
    supports_vision: !!params.supports_vision,
    temperature: temperature === '' ? null : Number(temperature),
    top_p: topP === '' ? null : Number(topP),
    dimension,
    spec: params.spec ?? null,
    custom_headers: normalizedMap(params.custom_headers),
    extra_config: normalizedMap(params.extra_config),
  }
  measuredDimensions[form.name] = dimension
}

function isAlive(connectionId: string, modelId: string, turn: number) {
  return props.connection.id === connectionId && props.model.id === modelId &&
    generation === turn && !lifecycle.signal.aborted
}
async function loadDetail() {
  const turn = generation
  const requestSeq = ++loadSeq
  const connectionId = props.connection.id
  const modelId = props.model.id
  loading.value = true
  loadError.value = ''
  try {
    const value = await getModel(modelId)
    if (requestSeq !== loadSeq || turn !== generation || props.connection.id !== connectionId || props.model.id !== modelId) return
    detail.value = value
    hydrate(value)
  } catch (reason) {
    if (requestSeq !== loadSeq || turn !== generation) return
    detail.value = null
    loadError.value = errorText(reason, t('modelSettings.service.params.loadFailed'))
  } finally {
    if (requestSeq === loadSeq && turn === generation) loading.value = false
  }
}
function resetSession() {
  generation++
  loadSeq++
  lifecycle.abort()
  lifecycle = new AbortController()
  for (const key of Object.keys(measuredDimensions)) delete measuredDimensions[key]
  Object.assign(form, emptyForm())
  detail.value = null
  original.value = null
  loading.value = false
  loadError.value = ''
  formError.value = ''
  saving.value = false
  measuring.value = false
  credentialSaving.value = false
  measurementNote.value = ''
  advancedOpen.value = false
  for (const input of [measureKeyInput.value, apiKeyInput.value, appSecretInput.value]) {
    if (input) input.value = ''
  }
}
function takeInput(input?: HTMLInputElement) {
  if (!input) return ''
  const value = input.value.trim()
  input.value = ''
  return value
}
async function recheckAfterWrite(connectionId: string, modelId: string, turn: number) {
  if (!isAlive(connectionId, modelId, turn)) return null
  if (props.model.type === 'VLLM') return {}
  let check: ModelCheck | undefined
  let checkError = ''
  try {
    check = await bankModelService.checkModel(modelId, lifecycle.signal)
  } catch (reason) {
    checkError = errorText(reason, t('modelSettings.service.params.autoCheckFailed'))
  }
  if (!isAlive(connectionId, modelId, turn)) return null
  return { check, checkError }
}

async function measureDimension() {
  if (busy.value || controlsDisabled.value || !isEmbedding.value || dimensionLocked.value) return
  const modelName = currentName.value
  if (!validCandidateID(modelName)) { formError.value = t('modelSettings.service.common.invalidModelId'); return }
  let key = takeInput(measureKeyInput.value)
  if (!key && !props.connection.key_configured) {
    formError.value = t('modelSettings.service.params.measureNeedsKey')
    return
  }
  const connectionId = props.connection.id
  const modelId = props.model.id
  const turn = generation
  measuring.value = true
  formError.value = ''
  measurementNote.value = ''
  try {
    const input: CandidateCheckInput = { provider: props.connection.provider, name: modelName, type: 'Embedding' }
    if (key) input.api_key = key
    const result = await bankModelService.checkCandidate(connectionId, input, lifecycle.signal)
    if (!isAlive(connectionId, modelId, turn) || currentName.value !== modelName) return
    if (!result.ok) {
      const detail = errorText(result.reason || '', t('modelSettings.service.params.measureRejected'), [key])
      formError.value = t('modelSettings.service.params.measureFailed', { reason: detail })
      return
    }
    if (!result.dimension || !validDimension(result.dimension)) {
      formError.value = t('modelSettings.service.params.measureInvalid')
      return
    }
    measuredDimensions[modelName] = result.dimension
    form.dimension = result.dimension
    measurementNote.value = t('modelSettings.service.params.dimensionMeasured', { value: result.dimension })
  } catch (reason) {
    if (!isAlive(connectionId, modelId, turn) || currentName.value !== modelName) return
    const detail = errorText(reason, t('modelSettings.service.params.measureRejected'), [key])
    formError.value = t('modelSettings.service.params.measureFailed', { reason: detail })
  } finally {
    key = ''
    if (generation === turn) measuring.value = false
  }
}

async function save() {
  if (saving.value || controlsDisabled.value) return
  const state = buildPatch()
  if (state.error) { formError.value = state.error; return }
  if (!state.patch || !Object.keys(state.patch).length) {
    formError.value = t('modelSettings.service.params.noChanges')
    return
  }
  const connectionId = props.connection.id
  const modelId = props.model.id
  const turn = generation
  saving.value = true
  formError.value = ''
  measurementNote.value = ''
  try {
    await bankModelService.patchModel(modelId, state.patch as ModelPatchInput, lifecycle.signal)
    const result = await recheckAfterWrite(connectionId, modelId, turn)
    if (result) emit('saved', { id: modelId, ...result })
  } catch (reason) {
    if (!isAlive(connectionId, modelId, turn)) return
    const detail = errorText(reason, t('modelSettings.service.common.retryLater'))
    formError.value = t('modelSettings.service.params.saveFailed', { reason: detail })
  } finally {
    if (generation === turn) saving.value = false
  }
}

async function saveCredentials() {
  if (busy.value || controlsDisabled.value) return
  if (!detail.value) { formError.value = t('modelSettings.service.params.detailNotReady'); return }
  if (dirty.value) { formError.value = t('modelSettings.service.params.credentialDirty'); return }
  let apiKey = takeInput(apiKeyInput.value)
  let appSecret = takeInput(appSecretInput.value)
  if (!apiKey && !appSecret) { formError.value = t('modelSettings.service.params.credentialNeedsValue'); return }
  const connectionId = props.connection.id
  const modelId = props.model.id
  const turn = generation
  const payload: Partial<Record<'api_key' | 'app_secret', string>> = {}
  if (apiKey) payload.api_key = apiKey
  if (appSecret) payload.app_secret = appSecret
  credentialSaving.value = true
  formError.value = ''
  try {
    await putModelCredentials(modelId, payload)
    apiKey = ''
    appSecret = ''
    const result = await recheckAfterWrite(connectionId, modelId, turn)
    if (result) emit('saved', { id: modelId, ...result })
  } catch (reason) {
    if (!isAlive(connectionId, modelId, turn)) return
    const detail = errorText(reason, t('modelSettings.service.common.retryLater'), [apiKey, appSecret])
    formError.value = t('modelSettings.service.params.credentialFailed', { reason: detail })
  } finally {
    apiKey = ''
    appSecret = ''
    if (generation === turn) credentialSaving.value = false
  }
}

function onVisible(value: boolean) {
  if (!value && !busy.value) emit('close')
}

watch(() => [props.connection.id, props.model.id] as const, () => {
  resetSession()
  void loadDetail()
}, { immediate: true })
watch(() => form.name, value => {
  if (!isEmbedding.value || nameLocked.value || !original.value) return
  const cached = measuredDimensions[value.trim()]
  if (typeof cached === 'number') form.dimension = cached
})
watch(form, () => {
  if (!saving.value && !credentialSaving.value) formError.value = ''
}, { deep: true })
onBeforeUnmount(() => {
  generation++
  loadSeq++
  lifecycle.abort()
})
</script>

<template>
  <SettingDrawer :visible="true" :title="$t('modelSettings.service.params.title')" :description="description"
    width="620px" :resizable="false"
    :z-index="2300" :confirm-text="$t('modelSettings.service.params.save')"
    :cancel-text="$t('modelSettings.service.common.cancel')" :confirm-loading="saving"
    :confirm-disabled="!canSave" :cancel-disabled="busy" :close-on-overlay-click="!busy"
    :close-on-esc-keydown="!busy" @confirm="save" @update:visible="onVisible">
    <div class="params">
      <div v-if="loading" class="state" role="status">
        <p>{{ $t('modelSettings.service.params.loading') }}</p>
      </div>
      <div v-else-if="loadError" class="error-box" role="alert">
        <span>{{ loadError }}</span>
        <button type="button" class="link-btn" @click="loadDetail">{{ $t('modelSettings.service.common.retry') }}</button>
      </div>
      <template v-else-if="detail">
        <p v-if="controlsDisabled" class="notice" role="status">
          {{ !connection.editable
            ? $t('modelSettings.service.params.localReadOnly')
            : $t('modelSettings.service.params.disabledNotice') }}
        </p>
        <p v-if="vectorUnavailable" class="warning" role="alert">
          {{ $t('modelSettings.service.common.vectorUnavailable', { count: usedLibraries }) }}
        </p>
        <p v-if="isLockedVector" class="warning lock-line" role="status">
          <t-icon name="lock-on" size="16px" aria-hidden="true" />{{ lockMessage }}
        </p>

        <section class="panel">
          <h4>{{ $t('modelSettings.service.params.general') }}</h4>
          <div class="field-grid">
            <label class="field field--wide">
              <span>{{ $t('modelSettings.service.common.displayName') }}</span>
              <input v-model="form.display_name" type="text" maxlength="255" :disabled="controlsDisabled || busy" />
              <small>{{ $t('modelSettings.service.common.displayNameHint') }}</small>
            </label>
            <label class="field field--wide">
              <span>{{ $t('modelSettings.service.common.remoteId') }}</span>
              <input v-model="form.name" type="text" maxlength="100" spellcheck="false" autocomplete="off"
                :disabled="controlsDisabled || busy || nameLocked" />
              <small v-if="!nameLocked">{{ $t('modelSettings.service.common.remoteIdHint') }}</small>
            </label>
            <div class="field field--wide">
              <span>{{ $t('modelSettings.service.common.purpose') }}</span>
              <div class="readonly">{{ typeLabel }}</div>
              <small>{{ $t('modelSettings.service.common.purposeFixed') }}</small>
            </div>
          </div>
        </section>

        <section class="panel">
          <h4>{{ $t('modelSettings.service.params.generation') }}</h4>
          <div class="field-grid">
            <template v-if="hasContext">
              <label class="field">
                <span>{{ $t('modelSettings.service.params.contextWindow') }}</span>
                <input :value="form.context_window" type="text" inputmode="numeric"
                  :placeholder="$t('modelSettings.service.params.contextWindowPlaceholder')"
                  :disabled="controlsDisabled || busy" @input="form.context_window = ($event.target as HTMLInputElement).value" />
                <small>{{ $t('modelSettings.service.params.contextWindowHint') }}</small>
              </label>
              <label class="field">
                <span>{{ $t('modelSettings.service.params.maxOutputTokens') }}</span>
                <input :value="form.max_output_tokens" type="text" inputmode="numeric"
                  :placeholder="$t('modelSettings.service.params.maxOutputTokensPlaceholder')"
                  :disabled="controlsDisabled || busy" @input="form.max_output_tokens = ($event.target as HTMLInputElement).value" />
                <small>{{ $t('modelSettings.service.params.maxOutputTokensHint') }}</small>
              </label>
            </template>
            <label v-if="hasConcurrency" class="field">
              <span>{{ $t('modelSettings.service.params.maxConcurrency') }}</span>
              <input :value="form.max_concurrency" type="text" inputmode="numeric"
                :placeholder="$t('modelSettings.service.params.maxConcurrencyPlaceholder')"
                :disabled="controlsDisabled || busy" @input="form.max_concurrency = ($event.target as HTMLInputElement).value" />
              <small>{{ $t('modelSettings.service.params.maxConcurrencyHint') }}</small>
            </label>
            <label v-if="hasVisionToggle" class="field">
              <span class="check-line">
                <input v-model="form.supports_vision" type="checkbox" :disabled="controlsDisabled || busy" />
                <span>{{ $t('modelSettings.service.params.supportsVision') }}</span>
              </span>
              <small>{{ $t('modelSettings.service.params.supportsVisionHint') }}</small>
            </label>
            <p v-else-if="type === 'VLLM'" class="field field--wide muted">
              {{ $t('modelSettings.service.params.visionFixed') }}
            </p>

            <div v-if="isEmbedding" class="field field--wide dimension-row">
              <span>{{ $t('modelSettings.service.params.dimension') }}</span>
              <div class="dimension-line">
                <strong class="readonly dimension-value">{{ dimensionSummary }}</strong>
                <button type="button" class="link-btn" :disabled="controlsDisabled || busy || dimensionLocked"
                  @click="measureDimension">
                  {{ measuring
                    ? $t('modelSettings.service.params.measuring')
                    : $t('modelSettings.service.params.measure') }}
                </button>
              </div>
              <small v-if="!dimensionLocked">{{ dimensionHint }}</small>
              <template v-if="!dimensionLocked && !connection.key_configured">
                <label class="sub-field">
                  <span>{{ $t('modelSettings.service.common.currentApiKey') }}</span>
                  <input ref="measureKeyInput" type="password" autocomplete="new-password" spellcheck="false"
                    autocapitalize="off" :placeholder="$t('modelSettings.service.params.measureKeyPlaceholder')"
                    :disabled="controlsDisabled || busy" />
                </label>
                <small>{{ $t('modelSettings.service.params.measureNeedsKey') }}</small>
              </template>
            </div>

            <template v-if="isQA">
              <label class="field">
                <span>{{ $t('modelSettings.service.params.temperature') }}</span>
                <input :value="form.temperature" type="text" inputmode="decimal"
                  :placeholder="$t('modelSettings.service.params.unsetPlaceholder')"
                  :disabled="controlsDisabled || busy" @input="form.temperature = ($event.target as HTMLInputElement).value" />
                <small>{{ $t('modelSettings.service.params.temperatureHint') }}</small>
              </label>
              <label class="field">
                <span>{{ $t('modelSettings.service.params.topP') }}</span>
                <input :value="form.top_p" type="text" inputmode="decimal"
                  :placeholder="$t('modelSettings.service.params.unsetPlaceholder')"
                  :disabled="controlsDisabled || busy" @input="form.top_p = ($event.target as HTMLInputElement).value" />
                <small>{{ $t('modelSettings.service.params.topPHint') }}</small>
              </label>
              <p class="notice field--wide employee-note">{{ $t('modelSettings.service.params.employeeOnly') }}</p>
            </template>
          </div>
        </section>

        <button type="button" class="advanced-toggle" :aria-expanded="advancedOpen" @click="advancedOpen = !advancedOpen">
          <t-icon name="chevron-right" size="16px" :class="{ open: advancedOpen }" aria-hidden="true" />
          <span>{{ $t('modelSettings.service.params.advanced') }}</span>
        </button>
        <section v-if="advancedOpen" class="panel advanced-body">
          <p class="muted">{{ $t('modelSettings.service.params.advancedHint') }}</p>
          <label class="field">
            <span>{{ $t('modelSettings.service.params.spec') }}</span>
            <textarea v-model="form.spec" rows="5" spellcheck="false"
              :placeholder="$t('modelSettings.service.params.specPlaceholder')"
              :disabled="controlsDisabled || busy || specLocked" />
            <small v-if="!specLocked">{{ $t('modelSettings.service.params.specHint') }}</small>
          </label>
          <div class="field">
            <span>{{ $t('modelSettings.service.params.customHeaders') }}</span>
            <small>{{ $t('modelSettings.service.params.customHeadersHint') }}</small>
            <p v-if="!form.custom_headers.length" class="muted">
              {{ $t('modelSettings.service.params.headersEmpty') }}
            </p>
            <div v-for="(row, index) in form.custom_headers" :key="row.id" class="kv-row">
              <input v-model="row.key" type="text" :placeholder="$t('modelSettings.service.params.keyPlaceholder')"
                spellcheck="false"
                :aria-label="$t('modelSettings.service.params.headerKeyAria', { index: index + 1 })"
                :disabled="controlsDisabled || busy" />
              <input v-model="row.value" type="text" :placeholder="$t('modelSettings.service.params.valuePlaceholder')"
                spellcheck="false"
                :aria-label="$t('modelSettings.service.params.headerValueAria', { index: index + 1 })"
                :disabled="controlsDisabled || busy" />
              <button type="button" class="link-btn" :disabled="controlsDisabled || busy"
                @click="removeRow(form.custom_headers, index)">
                {{ $t('modelSettings.service.common.remove') }}
              </button>
            </div>
            <button type="button" class="link-btn add-btn" :disabled="controlsDisabled || busy"
              @click="addRow(form.custom_headers)">+ {{ $t('modelSettings.service.params.addHeader') }}</button>
          </div>
          <div class="field">
            <span>{{ $t('modelSettings.service.params.extraConfig') }}</span>
            <small v-if="!extraLocked">{{ $t('modelSettings.service.params.extraConfigHint') }}</small>
            <p v-if="!form.extra_config.length" class="muted">
              {{ $t('modelSettings.service.params.extraConfigEmpty') }}
            </p>
            <div v-for="(row, index) in form.extra_config" :key="row.id" class="kv-row">
              <input v-model="row.key" type="text" :placeholder="$t('modelSettings.service.params.keyPlaceholder')"
                spellcheck="false"
                :aria-label="$t('modelSettings.service.params.extraKeyAria', { index: index + 1 })"
                :disabled="controlsDisabled || busy || extraLocked" />
              <input v-model="row.value" type="text" :placeholder="$t('modelSettings.service.params.valuePlaceholder')"
                spellcheck="false"
                :aria-label="$t('modelSettings.service.params.extraValueAria', { index: index + 1 })"
                :disabled="controlsDisabled || busy || extraLocked" />
              <button type="button" class="link-btn" :disabled="controlsDisabled || busy || extraLocked"
                @click="removeRow(form.extra_config, index)">
                {{ $t('modelSettings.service.common.remove') }}
              </button>
            </div>
            <button type="button" class="link-btn add-btn" :disabled="controlsDisabled || busy || extraLocked"
              @click="addRow(form.extra_config)">+ {{ $t('modelSettings.service.params.addExtra') }}</button>
          </div>
          <div class="credential-block">
            <span>{{ $t('modelSettings.service.params.singleKey') }}</span>
            <small>{{ $t('modelSettings.service.params.singleKeyHint') }}</small>
            <p class="muted">{{ apiKeyStatus }}</p>
            <p class="muted">{{ appSecretStatus }}</p>
            <p v-if="extraCredentialCount" class="muted">
              {{ $t('modelSettings.service.params.extraCredentials', { count: extraCredentialCount }) }}
            </p>
            <div class="field-grid">
              <label class="field">
                <span>{{ $t('modelSettings.service.params.newApiKey') }}</span>
                <input ref="apiKeyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
                  :placeholder="$t('modelSettings.service.params.credentialPlaceholder')"
                  :disabled="controlsDisabled || busy || dirty" />
              </label>
              <label class="field">
                <span>{{ $t('modelSettings.service.params.newAppSecret') }}</span>
                <input ref="appSecretInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
                  :placeholder="$t('modelSettings.service.params.credentialPlaceholder')"
                  :disabled="controlsDisabled || busy || dirty" />
              </label>
            </div>
            <p v-if="dirty" class="muted">{{ $t('modelSettings.service.params.credentialDirty') }}</p>
            <button type="button" class="secondary-btn" :disabled="controlsDisabled || busy || dirty"
              @click="saveCredentials">
              {{ credentialSaving
                ? $t('modelSettings.service.params.credentialSaving')
                : $t('modelSettings.service.params.saveCredential') }}
            </button>
          </div>
        </section>
      </template>
    </div>
    <template #footer-extra>
      <p v-if="visibleError" class="error-box" role="alert">{{ visibleError }}</p>
      <p v-else-if="measurementNote" class="ok-note" role="status">{{ measurementNote }}</p>
    </template>
  </SettingDrawer>
</template>

<style scoped>
.params {
  container-type: inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-3);
  color: var(--app-ink);
  font-size: var(--app-text-sm);
  line-height: 1.55;
}
.state {
  display: grid;
  gap: var(--app-space-1);
  padding: var(--app-space-4);
  background: var(--app-surface);
  border-radius: var(--app-radius-lg);
  color: var(--app-ink-2);
}
.panel {
  display: grid;
  gap: var(--app-space-3);
  padding: var(--app-space-3) var(--app-space-4);
  background: var(--app-bg);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
}
.panel h4,
.field > span,
.credential-block > span {
  margin: 0;
  color: var(--app-ink);
  font-weight: 600;
}
.panel h4 { font-size: var(--app-text-base); }
.field > span,
.credential-block > span { font-weight: 500; }
.field-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--app-space-3);
}
.field {
  display: grid;
  gap: var(--app-space-1);
  min-width: 0;
  color: var(--app-ink-2);
}
.field--wide { grid-column: 1 / -1; }
small,
.muted {
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
input:not([type=checkbox]),
textarea,
select {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 34px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-bg);
  color: var(--app-ink);
  font: inherit;
}
textarea {
  padding-block: var(--app-space-2);
  resize: vertical;
  font-family: var(--app-font-family-mono);
}
input:disabled,
textarea:disabled,
button:disabled {
  opacity: .55;
  cursor: default;
}
input:focus-visible,
textarea:focus-visible,
button:focus-visible {
  outline: 2px solid var(--app-ink);
  outline-offset: 2px;
}
.readonly {
  display: flex;
  align-items: center;
  min-height: 34px;
  padding: 0 var(--app-space-3);
  background: var(--app-surface);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  color: var(--app-ink);
}
.check-line {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-height: 34px;
  color: var(--app-ink);
  cursor: pointer;
}
.check-line input {
  width: 16px;
  height: 16px;
  margin: 0;
  accent-color: var(--app-ink);
}
.dimension-row { gap: var(--app-space-2); }
.dimension-line {
  display: flex;
  align-items: center;
  gap: var(--app-space-3);
  flex-wrap: wrap;
}
.dimension-value {
  flex: 0 0 auto;
  min-width: 110px;
}
.sub-field { display: grid; gap: var(--app-space-1); }
.notice,
.warning,
.error-box,
.ok-note {
  margin: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
  overflow-wrap: anywhere;
}
.notice { background: var(--app-surface); color: var(--app-ink-2); }
.warning {
  background: var(--app-status-pending-bg);
  color: var(--app-status-pending);
}
.error-box {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  flex-wrap: wrap;
  background: var(--app-status-danger-bg);
  color: var(--app-status-danger);
}
.ok-note {
  background: var(--app-status-ok-bg);
  color: var(--app-status-ok);
}
.lock-line {
  display: flex;
  align-items: flex-start;
  gap: var(--app-space-2);
}
.employee-note {
  color: var(--app-ink);
  background: var(--app-sidebar);
}
.advanced-toggle {
  display: inline-flex;
  align-items: center;
  gap: var(--app-space-2);
  justify-self: start;
  min-height: 34px;
  padding: 0 var(--app-space-2);
  border: 0;
  border-radius: var(--app-radius-md);
  background: none;
  color: var(--app-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.advanced-toggle .open { transform: rotate(90deg); }
.advanced-body { gap: var(--app-space-4); }
.kv-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
  gap: var(--app-space-2);
  align-items: center;
}
.link-btn,
.secondary-btn {
  min-height: 30px;
  padding: var(--app-space-1) var(--app-space-2);
  border-radius: var(--app-radius-md);
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  cursor: pointer;
}
.link-btn {
  border: 0;
  background: none;
}
.add-btn { justify-self: start; }
.secondary-btn {
  justify-self: start;
  min-height: 34px;
  padding-inline: var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  background: var(--app-bg);
}
.credential-block {
  display: grid;
  gap: var(--app-space-2);
  padding-top: var(--app-space-3);
  border-top: 1px solid var(--app-line);
}
@container (max-width: 520px) {
  .field-grid { grid-template-columns: minmax(0, 1fr); }
  .kv-row { grid-template-columns: minmax(0, 1fr) auto; }
  .kv-row input:nth-child(2) { grid-column: 1; }
  .kv-row button {
    grid-column: 2;
    grid-row: 1 / span 2;
  }
}
</style>
