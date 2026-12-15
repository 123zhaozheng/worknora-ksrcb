<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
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

const copy = {
  title: '模型参数',
  description: (connection: string, model: string) => `${connection} · ${model}`,
  loading: '正在读取模型详情…',
  loadFailed: '无法读取模型详情，请稍后重试。',
  retry: '重试',
  general: '基本信息',
  displayName: '显示名称',
  displayNameHint: '仅用于界面展示，留空时显示远端模型 ID。',
  remoteId: '远端模型 ID',
  remoteIdHint: '实际发送给服务商的模型 ID。',
  purpose: '用途',
  purposeFixed: '已保存的模型不可修改用途，如需更换请新建模型。',
  typeLabels: { KnowledgeQA: '对话与摘要', Embedding: '向量', Rerank: '重排', VLLM: '视觉' },
  generation: '模型参数',
  contextWindow: '上下文窗口',
  contextWindowHint: '留空为 0，沿用后端默认 200K。',
  contextWindowPlaceholder: '留空使用默认 200K',
  maxOutputTokens: '最大输出 tokens',
  maxOutputTokensHint: '留空为 0，沿用模型目录默认值。',
  maxOutputTokensPlaceholder: '留空使用默认',
  maxConcurrency: '后台并发上限',
  maxConcurrencyHint: '0 或留空沿用全局默认，不影响交互式对话。',
  maxConcurrencyPlaceholder: '0 表示沿用全局默认',
  supportsVision: '支持图像输入',
  supportsVisionHint: '允许该模型接收图片等多模态输入。',
  visionFixed: '视觉模型固定支持图像输入。',
  dimension: '向量维度',
  dimensionHint: '修改维度必须来自实测，保存后会自动复测。',
  dimensionValue: (value: number) => (value > 0 ? `${value} 维` : '尚未实测'),
  dimensionStale: '需重新实测',
  remeasureRequired: '远端模型 ID 已变更，请先重新实测维度；旧测量结果不会用于新名称。',
  measure: '实测维度',
  measuring: '实测中…',
  dimensionMeasured: (value: number) => `实测完成：${value} 维，保存后生效。`,
  measureKey: '本次 API Key',
  measureKeyPlaceholder: '输入本次密钥',
  measureNeedsKey: '该连接尚未保存密钥，实测维度前请输入本次 API Key。',
  measureInvalid: '实测向量维度不在 128–4096 范围内，无法保存。',
  measureRejected: '请核对连接密钥、地址和模型状态。',
  temperature: '温度',
  temperatureHint: '范围 0–2，留空表示未设置。',
  topP: 'Top-P',
  topPHint: '范围大于 0 且不超过 1，留空表示未设置。',
  unsetPlaceholder: '未设置',
  employeeOnly: '仅用于昆小知员工问答的对话模型。当前原文摘答不调用对话模型。',
  advanced: '高级参数',
  advancedHint: '协议覆盖、请求头与厂商字段。',
  spec: '协议与能力覆盖（spec）',
  specHint: 'JSON 对象，可包含 api、reasoning、input、context_window、max_output_tokens、thinking_levels、compat；留空遵循模型目录默认。',
  specPlaceholder: '留空使用模型目录默认',
  specInvalid: 'spec JSON 无效：',
  specMustBeObject: 'spec 必须是 JSON 对象，或留空。',
  customHeaders: '自定义请求头',
  customHeadersHint: '调用远程模型时附加；Authorization、Content-Type 等保留头会被运行期忽略。',
  headersEmpty: '暂无自定义请求头。',
  addHeader: '添加请求头',
  extraConfig: '厂商字段（extra_config）',
  extraConfigHint: '密钥类字段不会显示，修改其他厂商字段时会保留已有密钥。',
  extraConfigEmpty: '暂无厂商字段。',
  addExtra: '添加厂商字段',
  keyPlaceholder: '名称',
  valuePlaceholder: '值',
  remove: '移除',
  singleKey: '单独密钥（覆盖连接密钥）',
  singleKeyHint: '仅覆盖当前模型，不影响连接密钥；留空不会清空已有密钥。',
  apiKeyConfigured: (configured: boolean) => (configured ? 'API Key：已配置' : 'API Key：未配置（沿用连接密钥）'),
  appSecretConfigured: (configured: boolean) => (configured ? 'App Secret：已配置' : 'App Secret：未配置'),
  extraCredentials: (count: number) => `另有 ${count} 项厂商密钥已配置。`,
  newApiKey: '新的单独 API Key',
  newAppSecret: '新的 App Secret（可选）',
  credentialPlaceholder: '输入新值',
  saveCredential: '保存单独密钥并复测',
  credentialSaving: '正在更新密钥并复测…',
  credentialNeedsValue: '请输入新的 API Key 或 App Secret。',
  credentialDirty: '当前有未保存的参数修改，请先保存或取消后再更新单独密钥。',
  credentialFailed: '更新单独密钥失败：',
  lockLibraries: (count: number) => `被 ${count} 个库使用，修改会使存量向量失效，请新建模型。`,
  lockDefault: '该模型为全行默认向量模型，身份字段已锁定；如需更换请新建模型。',
  lockGeneric: '该模型已被使用，身份字段已锁定，请新建模型。',
  remoteIdLocked: '远端模型 ID 已锁定。',
  dimensionLocked: '向量维度已锁定。',
  specLocked: '协议与能力覆盖（spec）已锁定。',
  extraLocked: '被使用的向量模型已锁定厂商字段。',
  vectorUnavailable: (count: number) => `该向量模型当前不可用，影响 ${count} 个库的上传与检索。绑定保持不变，请检查连接密钥或服务状态后重新检测。`,
  localReadOnly: '本地连接为只读，不能编辑模型参数。',
  disabledNotice: '连接有未保存修改或正在处理其他操作，暂时不能编辑模型参数。',
  cancel: '取消',
  save: '保存并复测',
  noChanges: '没有需要保存的修改。',
  detailNotReady: '模型详情尚未加载，请稍后重试。',
  displayNameTooLong: '显示名称不能超过 255 个字符。',
  invalidModelId: '请填写有效的模型 ID（不超过 100 个字符，不含网址或无效路径）。',
  integerError: (field: string) => `${field}必须是非负整数。`,
  temperatureRange: '温度取值范围为 0 至 2。',
  topPRange: 'Top-P 取值范围为大于 0 且不超过 1。',
  dimensionRange: '向量维度必须为 128–4096 之间的整数。',
  headerKeyRequired: '存在未填写名称的请求头。',
  headerDuplicate: (key: string) => `请求头名称重复：${key}。`,
  extraKeyRequired: '存在未填写名称的厂商字段。',
  extraDuplicate: (key: string) => `厂商字段名称重复：${key}。`,
  saveFailed: '保存模型参数失败：',
  measureFailed: '维度实测失败：',
  autoCheckFailed: '自动复测请求失败，请稍后手动检测。',
} as const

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
  if (usedLibraries.value > 0) return copy.lockLibraries(usedLibraries.value)
  if (props.model.usage.default_for.includes('embedding')) return copy.lockDefault
  return copy.lockGeneric
})
const vectorUnavailable = computed(() => isEmbedding.value && usedLibraries.value > 0 && props.model.check?.ok === false)
const controlsDisabled = computed(() => !!props.disabled || !props.connection.editable)
const busy = computed(() => saving.value || measuring.value || credentialSaving.value)
const modelLabel = computed(() => props.model.display_name.trim() || props.model.name)
const description = computed(() => copy.description(props.connection.display_name, modelLabel.value))
const apiKeyConfigured = computed(() => !!detail.value?.credentials?.api_key?.configured)
const appSecretConfigured = computed(() => !!detail.value?.credentials?.app_secret?.configured)
const extraCredentialCount = computed(() => Object.entries(detail.value?.credentials ?? {})
  .filter(([key, value]) => key !== 'api_key' && key !== 'app_secret' && value?.configured).length)
const currentName = computed(() => form.name.trim())
const dimensionStale = computed(() => isEmbedding.value && !nameLocked.value && !!original.value &&
  !Object.prototype.hasOwnProperty.call(measuredDimensions, currentName.value))
const dimensionSummary = computed(() => dimensionStale.value ? copy.dimensionStale : copy.dimensionValue(form.dimension))
const dimensionHint = computed(() => {
  if (dimensionStale.value) return copy.remeasureRequired
  return copy.dimensionHint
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
    if (!key) return { error: kind === 'headers' ? copy.headerKeyRequired : copy.extraKeyRequired }
    if (Object.prototype.hasOwnProperty.call(map, key)) {
      return { error: kind === 'headers' ? copy.headerDuplicate(key) : copy.extraDuplicate(key) }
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
  if (!/^\d+$/.test(text)) return { error: copy.integerError(field) }
  const value = Number(text)
  return Number.isSafeInteger(value) && value >= 0 ? { value } : { error: copy.integerError(field) }
}
function parseTemperature(): { value?: number | null; error?: string } {
  const text = form.temperature.trim()
  if (!text) return { value: null }
  const value = Number(text)
  return Number.isFinite(value) && value >= 0 && value <= 2 ? { value } : { error: copy.temperatureRange }
}
function parseTopP(): { value?: number | null; error?: string } {
  const text = form.top_p.trim()
  if (!text) return { value: null }
  const value = Number(text)
  return Number.isFinite(value) && value > 0 && value <= 1 ? { value } : { error: copy.topPRange }
}
function parseSpec(): { value?: Record<string, unknown> | null; error?: string } {
  const text = form.spec.trim()
  if (!text) return { value: null }
  try {
    const value: unknown = JSON.parse(text)
    if (!value || typeof value !== 'object' || Array.isArray(value)) return { error: copy.specMustBeObject }
    return { value: value as Record<string, unknown> }
  } catch (reason) {
    return { error: copy.specInvalid + errorText(reason, '') }
  }
}
function buildPatch(): { patch?: Patch; error?: string } {
  const base = original.value
  if (!base || !detail.value) return { error: copy.detailNotReady }
  const patch: Patch = {}
  const displayName = form.display_name.trim()
  if (displayName.length > 255) return { error: copy.displayNameTooLong }
  if (displayName !== base.display_name) patch.display_name = displayName
  if (currentName.value !== base.name) {
    if (nameLocked.value) return { error: copy.remoteIdLocked }
    if (!validCandidateID(currentName.value)) return { error: copy.invalidModelId }
    if (isEmbedding.value && dimensionStale.value) return { error: copy.remeasureRequired }
    patch.name = currentName.value
  }
  if (hasContext.value) {
    const context = parseNonNegativeInt(form.context_window, copy.contextWindow)
    if (context.error) return { error: context.error }
    if (context.value !== base.context_window) patch.context_window = context.value
    const output = parseNonNegativeInt(form.max_output_tokens, copy.maxOutputTokens)
    if (output.error) return { error: output.error }
    if (output.value !== base.max_output_tokens) patch.max_output_tokens = output.value
  }
  if (hasConcurrency.value) {
    const concurrency = parseNonNegativeInt(form.max_concurrency, copy.maxConcurrency)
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
    if (dimensionLocked.value) return { error: copy.dimensionLocked }
    if (!validDimension(form.dimension)) return { error: copy.dimensionRange }
    patch.dimension = form.dimension
  }
  const spec = parseSpec()
  if (spec.error) return { error: spec.error }
  if (stable(spec.value) !== stable(base.spec)) {
    if (specLocked.value) return { error: copy.specLocked }
    patch.spec = spec.value ?? null
  }
  const headers = rowsToMap(form.custom_headers, 'headers')
  if (headers.error) return { error: headers.error }
  if (stable(headers.value) !== stable(base.custom_headers)) patch.custom_headers = headers.value
  const extras = rowsToMap(form.extra_config, 'extra')
  if (extras.error) return { error: extras.error }
  if (stable(extras.value) !== stable(base.extra_config)) {
    if (extraLocked.value) return { error: copy.extraLocked }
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
    loadError.value = errorText(reason, copy.loadFailed)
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
    checkError = errorText(reason, copy.autoCheckFailed)
  }
  if (!isAlive(connectionId, modelId, turn)) return null
  return { check, checkError }
}

async function measureDimension() {
  if (busy.value || controlsDisabled.value || !isEmbedding.value || dimensionLocked.value) return
  const modelName = currentName.value
  if (!validCandidateID(modelName)) { formError.value = copy.invalidModelId; return }
  let key = takeInput(measureKeyInput.value)
  if (!key && !props.connection.key_configured) { formError.value = copy.measureNeedsKey; return }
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
      formError.value = copy.measureFailed + errorText(result.reason || '', copy.measureRejected, [key])
      return
    }
    if (!result.dimension || !validDimension(result.dimension)) {
      formError.value = copy.measureInvalid
      return
    }
    measuredDimensions[modelName] = result.dimension
    form.dimension = result.dimension
    measurementNote.value = copy.dimensionMeasured(result.dimension)
  } catch (reason) {
    if (!isAlive(connectionId, modelId, turn) || currentName.value !== modelName) return
    formError.value = errorText(reason, copy.measureFailed, [key])
  } finally {
    key = ''
    if (generation === turn) measuring.value = false
  }
}

async function save() {
  if (saving.value || controlsDisabled.value) return
  const state = buildPatch()
  if (state.error) { formError.value = state.error; return }
  if (!state.patch || !Object.keys(state.patch).length) { formError.value = copy.noChanges; return }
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
    formError.value = errorText(reason, copy.saveFailed)
  } finally {
    if (generation === turn) saving.value = false
  }
}

async function saveCredentials() {
  if (busy.value || controlsDisabled.value) return
  if (!detail.value) { formError.value = copy.detailNotReady; return }
  if (dirty.value) { formError.value = copy.credentialDirty; return }
  let apiKey = takeInput(apiKeyInput.value)
  let appSecret = takeInput(appSecretInput.value)
  if (!apiKey && !appSecret) { formError.value = copy.credentialNeedsValue; return }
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
    formError.value = errorText(reason, copy.credentialFailed, [apiKey, appSecret])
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
  <SettingDrawer :visible="true" :title="copy.title" :description="description" width="620px" :resizable="false"
    :z-index="2300" :confirm-text="copy.save" :cancel-text="copy.cancel" :confirm-loading="saving"
    :confirm-disabled="!canSave" :cancel-disabled="busy" :close-on-overlay-click="!busy"
    :close-on-esc-keydown="!busy" @confirm="save" @update:visible="onVisible">
    <div class="params">
      <div v-if="loading" class="state" role="status">
        <p>{{ copy.loading }}</p>
      </div>
      <div v-else-if="loadError" class="error-box" role="alert">
        <span>{{ loadError }}</span>
        <button type="button" class="link-btn" @click="loadDetail">{{ copy.retry }}</button>
      </div>
      <template v-else-if="detail">
        <p v-if="controlsDisabled" class="notice" role="status">
          {{ !connection.editable ? copy.localReadOnly : copy.disabledNotice }}
        </p>
        <p v-if="vectorUnavailable" class="warning" role="alert">{{ copy.vectorUnavailable(usedLibraries) }}</p>
        <p v-if="isLockedVector" class="warning lock-line" role="status">
          <t-icon name="lock-on" size="16px" aria-hidden="true" />{{ lockMessage }}
        </p>

        <section class="panel">
          <h4>{{ copy.general }}</h4>
          <div class="field-grid">
            <label class="field field--wide">
              <span>{{ copy.displayName }}</span>
              <input v-model="form.display_name" type="text" maxlength="255" :disabled="controlsDisabled || busy" />
              <small>{{ copy.displayNameHint }}</small>
            </label>
            <label class="field field--wide">
              <span>{{ copy.remoteId }}</span>
              <input v-model="form.name" type="text" maxlength="100" spellcheck="false" autocomplete="off"
                :disabled="controlsDisabled || busy || nameLocked" />
              <small v-if="!nameLocked">{{ copy.remoteIdHint }}</small>
            </label>
            <div class="field field--wide">
              <span>{{ copy.purpose }}</span>
              <div class="readonly">{{ copy.typeLabels[type] }}</div>
              <small>{{ copy.purposeFixed }}</small>
            </div>
          </div>
        </section>

        <section class="panel">
          <h4>{{ copy.generation }}</h4>
          <div class="field-grid">
            <template v-if="hasContext">
              <label class="field">
                <span>{{ copy.contextWindow }}</span>
                <input :value="form.context_window" type="text" inputmode="numeric" :placeholder="copy.contextWindowPlaceholder"
                  :disabled="controlsDisabled || busy" @input="form.context_window = ($event.target as HTMLInputElement).value" />
                <small>{{ copy.contextWindowHint }}</small>
              </label>
              <label class="field">
                <span>{{ copy.maxOutputTokens }}</span>
                <input :value="form.max_output_tokens" type="text" inputmode="numeric" :placeholder="copy.maxOutputTokensPlaceholder"
                  :disabled="controlsDisabled || busy" @input="form.max_output_tokens = ($event.target as HTMLInputElement).value" />
                <small>{{ copy.maxOutputTokensHint }}</small>
              </label>
            </template>
            <label v-if="hasConcurrency" class="field">
              <span>{{ copy.maxConcurrency }}</span>
              <input :value="form.max_concurrency" type="text" inputmode="numeric" :placeholder="copy.maxConcurrencyPlaceholder"
                :disabled="controlsDisabled || busy" @input="form.max_concurrency = ($event.target as HTMLInputElement).value" />
              <small>{{ copy.maxConcurrencyHint }}</small>
            </label>
            <label v-if="hasVisionToggle" class="field">
              <span class="check-line">
                <input v-model="form.supports_vision" type="checkbox" :disabled="controlsDisabled || busy" />
                <span>{{ copy.supportsVision }}</span>
              </span>
              <small>{{ copy.supportsVisionHint }}</small>
            </label>
            <p v-else-if="type === 'VLLM'" class="field field--wide muted">{{ copy.visionFixed }}</p>

            <div v-if="isEmbedding" class="field field--wide dimension-row">
              <span>{{ copy.dimension }}</span>
              <div class="dimension-line">
                <strong class="readonly dimension-value">{{ dimensionSummary }}</strong>
                <button type="button" class="link-btn" :disabled="controlsDisabled || busy || dimensionLocked"
                  @click="measureDimension">{{ measuring ? copy.measuring : copy.measure }}</button>
              </div>
              <small v-if="!dimensionLocked">{{ dimensionHint }}</small>
              <template v-if="!dimensionLocked && !connection.key_configured">
                <label class="sub-field">
                  <span>{{ copy.measureKey }}</span>
                  <input ref="measureKeyInput" type="password" autocomplete="new-password" spellcheck="false"
                    autocapitalize="off" :placeholder="copy.measureKeyPlaceholder" :disabled="controlsDisabled || busy" />
                </label>
                <small>{{ copy.measureNeedsKey }}</small>
              </template>
            </div>

            <template v-if="isQA">
              <label class="field">
                <span>{{ copy.temperature }}</span>
                <input :value="form.temperature" type="text" inputmode="decimal" :placeholder="copy.unsetPlaceholder"
                  :disabled="controlsDisabled || busy" @input="form.temperature = ($event.target as HTMLInputElement).value" />
                <small>{{ copy.temperatureHint }}</small>
              </label>
              <label class="field">
                <span>{{ copy.topP }}</span>
                <input :value="form.top_p" type="text" inputmode="decimal" :placeholder="copy.unsetPlaceholder"
                  :disabled="controlsDisabled || busy" @input="form.top_p = ($event.target as HTMLInputElement).value" />
                <small>{{ copy.topPHint }}</small>
              </label>
              <p class="notice field--wide employee-note">{{ copy.employeeOnly }}</p>
            </template>
          </div>
        </section>

        <button type="button" class="advanced-toggle" :aria-expanded="advancedOpen" @click="advancedOpen = !advancedOpen">
          <t-icon name="chevron-right" size="16px" :class="{ open: advancedOpen }" aria-hidden="true" />
          <span>{{ copy.advanced }}</span>
        </button>
        <section v-if="advancedOpen" class="panel advanced-body">
          <p class="muted">{{ copy.advancedHint }}</p>
          <label class="field">
            <span>{{ copy.spec }}</span>
            <textarea v-model="form.spec" rows="5" spellcheck="false" :placeholder="copy.specPlaceholder"
              :disabled="controlsDisabled || busy || specLocked" />
            <small v-if="!specLocked">{{ copy.specHint }}</small>
          </label>
          <div class="field">
            <span>{{ copy.customHeaders }}</span>
            <small>{{ copy.customHeadersHint }}</small>
            <p v-if="!form.custom_headers.length" class="muted">{{ copy.headersEmpty }}</p>
            <div v-for="(row, index) in form.custom_headers" :key="row.id" class="kv-row">
              <input v-model="row.key" type="text" :placeholder="copy.keyPlaceholder" spellcheck="false"
                :aria-label="`${copy.customHeaders} ${index + 1} ${copy.keyPlaceholder}`" :disabled="controlsDisabled || busy" />
              <input v-model="row.value" type="text" :placeholder="copy.valuePlaceholder" spellcheck="false"
                :aria-label="`${copy.customHeaders} ${index + 1} ${copy.valuePlaceholder}`" :disabled="controlsDisabled || busy" />
              <button type="button" class="link-btn" :disabled="controlsDisabled || busy"
                @click="removeRow(form.custom_headers, index)">{{ copy.remove }}</button>
            </div>
            <button type="button" class="link-btn add-btn" :disabled="controlsDisabled || busy"
              @click="addRow(form.custom_headers)">+ {{ copy.addHeader }}</button>
          </div>
          <div class="field">
            <span>{{ copy.extraConfig }}</span>
            <small v-if="!extraLocked">{{ copy.extraConfigHint }}</small>
            <p v-if="!form.extra_config.length" class="muted">{{ copy.extraConfigEmpty }}</p>
            <div v-for="(row, index) in form.extra_config" :key="row.id" class="kv-row">
              <input v-model="row.key" type="text" :placeholder="copy.keyPlaceholder" spellcheck="false"
                :aria-label="`${copy.extraConfig} ${index + 1} ${copy.keyPlaceholder}`" :disabled="controlsDisabled || busy || extraLocked" />
              <input v-model="row.value" type="text" :placeholder="copy.valuePlaceholder" spellcheck="false"
                :aria-label="`${copy.extraConfig} ${index + 1} ${copy.valuePlaceholder}`" :disabled="controlsDisabled || busy || extraLocked" />
              <button type="button" class="link-btn" :disabled="controlsDisabled || busy || extraLocked"
                @click="removeRow(form.extra_config, index)">{{ copy.remove }}</button>
            </div>
            <button type="button" class="link-btn add-btn" :disabled="controlsDisabled || busy || extraLocked"
              @click="addRow(form.extra_config)">+ {{ copy.addExtra }}</button>
          </div>
          <div class="credential-block">
            <span>{{ copy.singleKey }}</span>
            <small>{{ copy.singleKeyHint }}</small>
            <p class="muted">{{ copy.apiKeyConfigured(apiKeyConfigured) }}</p>
            <p class="muted">{{ copy.appSecretConfigured(appSecretConfigured) }}</p>
            <p v-if="extraCredentialCount" class="muted">{{ copy.extraCredentials(extraCredentialCount) }}</p>
            <div class="field-grid">
              <label class="field">
                <span>{{ copy.newApiKey }}</span>
                <input ref="apiKeyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
                  :placeholder="copy.credentialPlaceholder" :disabled="controlsDisabled || busy || dirty" />
              </label>
              <label class="field">
                <span>{{ copy.newAppSecret }}</span>
                <input ref="appSecretInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
                  :placeholder="copy.credentialPlaceholder" :disabled="controlsDisabled || busy || dirty" />
              </label>
            </div>
            <p v-if="dirty" class="muted">{{ copy.credentialDirty }}</p>
            <button type="button" class="secondary-btn" :disabled="controlsDisabled || busy || dirty"
              @click="saveCredentials">{{ credentialSaving ? copy.credentialSaving : copy.saveCredential }}</button>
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
