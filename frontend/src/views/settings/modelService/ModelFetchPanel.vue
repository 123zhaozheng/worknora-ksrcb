<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { validCandidateID } from '../bankModelCandidates'
import {
  bankModelService,
  type CandidateCheckInput,
  type Connection,
  type ConnectionModelType,
  type CreateConnectionModelsInput,
  type CreateModelResultItem,
  type DiscoverResult,
  type NewConnectionModel,
} from '@/api/bankModelService'

type Purpose = ConnectionModelType
type RowPurpose = Purpose | 'ignore'
type CheckState = 'idle' | 'checking' | 'passed' | 'failed'
type SaveState = 'idle' | 'saving' | 'saved' | 'failed' | 'unknown'
type Target = {
  name: string
  type: RowPurpose
  declaredDimension: string
  measuredDimension?: number
  checkState: CheckState
  checkedSignature?: string
  checkError: string
  saveState: SaveState
  saveError: string
  canRetry: boolean
  savedId?: string
}
type CandidateRow = Target & { key: string; selected: boolean; autoTried?: string }
type ManualForm = Target & { displayName: string }
type BatchBody = CreateConnectionModelsInput & { api_key?: string }

const props = withDefaults(defineProps<{
  connection: Connection
  initialMode?: 'fetch' | 'manual'
}>(), { initialMode: 'fetch' })
const emit = defineEmits<{ close: []; refresh: [] }>()

const copy = {
  title: '获取模型列表',
  description: (name: string, url: string) => `${name} · ${url}`,
  tabFetch: '获取模型列表',
  tabManual: '手动添加',
  storedKey: '已保存 API Key',
  noStoredKey: '尚未保存 API Key',
  tempKey: '本次 API Key',
  tempKeySavedPlaceholder: '留空使用已保存密钥',
  tempKeyRequiredPlaceholder: '输入 API Key',
  keyHint: '临时密钥仅用于本次操作，不会保存。',
  localReadOnly: '本地连接为只读，不能获取或添加模型。',
  fetch: '获取模型列表',
  fetching: '获取中…',
  fetched: (count: number) => `已获取 ${count} 个候选模型。`,
  noFetched: '未返回可导入的模型，请核对密钥权限或手动添加。',
  truncated: '列表已截断，可手动补充未列出的模型。',
  fetchKeyNeeded: '请输入 API Key 后获取。',
  fetchPending: '正在准备获取模型列表…',
  fetchNeedsKey: '输入 API Key 后，点击“获取模型列表”。',
  fetchingHint: '正在获取模型列表…',
  fetchFailed: '获取模型列表失败：',
  searchPlaceholder: '搜索候选模型',
  selectAll: '全选',
  invert: '反选',
  checkSelected: '检测所选',
  batchKeyNeeded: '批量检测需使用已保存密钥；可逐项输入本次密钥检测。',
  retryFailed: (count: number) => `重试失败项（${count}）`,
  added: '已添加',
  sameNameOther: '同名模型已用于其他用途',
  purposes: [
    { value: 'KnowledgeQA', label: '对话与摘要' },
    { value: 'Embedding', label: '向量' },
    { value: 'Rerank', label: '重排' },
    { value: 'VLLM', label: '视觉' },
    { value: 'ignore', label: '忽略' },
  ] as const,
  purposeAria: (name: string) => `${name} 的用途`,
  declaredDimension: '声明维度',
  declaredPlaceholder: '可选',
  declaredAria: (name: string) => `${name} 的声明维度`,
  dimensionLabel: (value: number) => `实测 ${value} 维`,
  needMeasure: '需实测维度',
  measure: '检测并实测',
  check: '检测',
  checking: '检测中…',
  checked: '检测通过',
  checkedDimension: (value: number) => `检测通过 · 实测 ${value} 维`,
  unchecked: '未检测',
  vllmUnsupported: '视觉模型暂不支持检测',
  ignored: '已忽略',
  checkFailed: '检测未通过',
  checkRejected: '请核对连接密钥、地址和模型用途。',
  keyNeeded: '请输入 API Key 后检测。',
  invalidId: '请填写有效的模型 ID。',
  dimensionInvalid: '实测向量维度不在 128–4096 范围内。',
  dimensionNeeded: '请先实测向量维度。',
  dimensionMismatch: (declared: number, measured?: number) => `声明 ${declared} 维，实测 ${measured ?? 0} 维，不一致，禁止保存。`,
  dimensionRange: '声明维度必须是 128–4096 之间的整数。',
  vectorMustMeasure: '请先完成向量实测，未保存。',
  refreshCheck: '刷新核对',
  partialHint: '未满足条件的项会保留并显示原因，不影响其他项保存。',
  saving: '保存中…',
  saveSelected: (count: number) => `保存所选（${count}）`,
  saveOne: '保存模型',
  retryOne: '重试保存',
  addedPassed: '已添加 · 检测通过',
  addedVisual: '已添加 · 视觉模型未检测',
  saveFailed: '保存失败：',
  saveUnknown: '保存结果未确认，请刷新并核对已添加项。',
  saveRejected: '未保存，请核对模型参数后重试。',
  saveKeyNeeded: '请输入 API Key 后保存。',
  alreadyExists: '该模型已存在于当前连接。',
  autoCheckNotPassed: '自动复测未通过',
  autoCheckFailed: (reason: string) => `自动复测未完成：${reason}`,
  autoCheckFallback: '请稍后手动检测。',
  existsNeedsCheck: '请手动检测',
  saveSummary: (ok: number, failed: number) => `本次成功 ${ok} 项，失败 ${failed} 项。`,
  selectionIncomplete: '所选模型暂无可保存项；请处理下方标注后重试。',
  manualTitle: '手动添加模型',
  manualHint: '填写远端模型 ID 并选择用途。对话与重排保存后自动复测；向量必须实测维度。',
  modelId: '远端模型 ID',
  modelIdPlaceholder: '例如：gpt-4o-mini',
  displayName: '显示名称（可选）',
  displayNamePlaceholder: '留空显示远端模型 ID',
  purpose: '用途',
  manualDuplicate: '该模型已在当前连接中，无需重复添加。',
  manualDisplayTooLong: '显示名称不能超过 255 个字符。',
  selectedCount: (selected: number, total: number) => `已选 ${selected} / ${total}`,
  noMatch: '没有匹配的候选模型。',
  close: '关闭',
  cancel: '取消',
} as const

const mode = ref<'fetch' | 'manual'>(props.initialMode)
const query = ref('')
const candidates = ref<CandidateRow[]>([])
const truncated = ref(false)
const fetching = ref(false)
const saving = ref(false)
const batchChecking = ref(false)
const fetchAttempted = ref(false)
const autoFetchAttempted = ref(false)
const probing = reactive(new Set<string>())
const sessionError = ref('')
const sessionNotice = ref('')
const keyInput = ref<HTMLInputElement>()
const manual = reactive<ManualForm>({
  name: '',
  displayName: '',
  type: 'KnowledgeQA',
  declaredDimension: '',
  measuredDimension: undefined,
  checkState: 'idle',
  checkedSignature: undefined,
  checkError: '',
  saveState: 'idle',
  saveError: '',
  canRetry: false,
  savedId: undefined,
})

let rowSeq = 0
let generation = 0
let lifecycle = new AbortController()

const editable = computed(() => props.connection.editable)
const busy = computed(() => fetching.value || saving.value || batchChecking.value || probing.size > 0)
const connectionName = computed(() => props.connection.display_name.trim() || props.connection.provider || '服务商')
const description = computed(() => copy.description(connectionName.value, props.connection.models_url || props.connection.base_url))
const visibleCandidates = computed(() => {
  const keyword = query.value.trim().toLowerCase()
  return keyword ? candidates.value.filter(row => row.name.toLowerCase().includes(keyword)) : candidates.value
})
const selectedRows = computed(() => candidates.value.filter(row =>
  row.selected && row.type !== 'ignore' && !existingSame(row) && row.saveState !== 'saved'))
const retryRows = computed(() => candidates.value.filter(row => row.saveState === 'failed' && row.canRetry))
const saveableSelectedRows = computed(() => selectedRows.value.filter(canAttemptSave))
const canSaveSelection = computed(() => saveableSelectedRows.value.length > 0)
const canSaveManual = computed(() => canAttemptSave(manual) && !manualDuplicate.value && manualDisplayValid.value)
const manualDuplicate = computed(() => !!manual.name.trim() && props.connection.models.some(model =>
  model.name === manual.name.trim() && model.type === manual.type))
const manualDisplayValid = computed(() => manual.displayName.trim().length <= 255)
const manualPurposes = copy.purposes.filter(option => option.value !== 'ignore')
const selectableVisibleCount = computed(() => visibleCandidates.value.filter(row =>
  row.type !== 'ignore' && !existingSame(row) && row.saveState !== 'saved').length)

function errorText(reason: unknown, fallback: string, secret = '') {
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
  const trimmed = secret.trim()
  if (trimmed) text = text.split(trimmed).join('***').split(secret).join('***')
  return text
}
function statusOf(reason: unknown) {
  if (!reason || typeof reason !== 'object') return undefined
  const value = reason as { status?: unknown; $httpStatus?: unknown }
  const raw = value.$httpStatus ?? value.status
  return typeof raw === 'number' ? raw : undefined
}
function alive(connectionId: string, turn = generation) {
  return props.connection.id === connectionId && turn === generation && !lifecycle.signal.aborted
}
function keyOf(target: Target) {
  return 'key' in target ? (target as CandidateRow).key : 'manual'
}
function signature(target: Target) {
  return `${target.name.trim()}\u0000${target.type}`
}
function isCheckable(type: RowPurpose): type is Exclude<Purpose, 'VLLM'> {
  return type === 'KnowledgeQA' || type === 'Embedding' || type === 'Rerank'
}
function validDimension(value?: number): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= 128 && value <= 4096
}
function parseDeclared(raw: string): { value?: number; error?: string } {
  const text = raw.trim()
  if (!text) return {}
  if (!/^\d+$/.test(text)) return { error: copy.dimensionRange }
  const value = Number(text)
  return validDimension(value) ? { value } : { error: copy.dimensionRange }
}
function dimensionIssue(target: Target) {
  if (target.type !== 'Embedding') return ''
  const declared = parseDeclared(target.declaredDimension)
  if (declared.error) return declared.error
  if (!validDimension(target.measuredDimension)) return copy.dimensionNeeded
  if (declared.value && declared.value !== target.measuredDimension) {
    return copy.dimensionMismatch(declared.value, target.measuredDimension)
  }
  return ''
}
function isVerified(target: Target) {
  if (!isCheckable(target.type) || target.checkState !== 'passed' ||
      target.checkedSignature !== signature(target)) return false
  return !dimensionIssue(target)
}
function existingSame(target: Target) {
  if (target.type === 'ignore') return false
  return props.connection.models.some(model => model.name === target.name.trim() && model.type === target.type)
}
function isAddedRow(row: CandidateRow) {
  return existingSame(row) || row.saveState === 'saved'
}
function isExistingOtherOnly(row: CandidateRow) {
  return props.connection.models.some(model => model.name === row.name.trim()) && !existingSame(row)
}
function canAttemptSave(target: Target) {
  if (target.type === 'ignore' || target.saveState === 'saved' || target.saveState === 'saving' ||
      target.saveState === 'unknown') return false
  if (!validCandidateID(target.name.trim()) || existingSame(target)) return false
  return target.type !== 'Embedding' || isVerified(target)
}
function resetTarget(target: Target) {
  target.measuredDimension = undefined
  target.checkState = 'idle'
  target.checkedSignature = undefined
  target.checkError = ''
  target.saveState = 'idle'
  target.saveError = ''
  target.canRetry = false
  target.savedId = undefined
  if ('autoTried' in target) (target as CandidateRow).autoTried = undefined
}
function resetManual() {
  resetTarget(manual)
  manual.name = ''
  manual.displayName = ''
  manual.type = 'KnowledgeQA'
  manual.declaredDimension = ''
}
function createRow(name: string, type: RowPurpose): CandidateRow {
  return {
    key: `candidate-${++rowSeq}`,
    name,
    type,
    selected: false,
    declaredDimension: '',
    measuredDimension: undefined,
    checkState: 'idle',
    checkedSignature: undefined,
    checkError: '',
    saveState: 'idle',
    saveError: '',
    canRetry: false,
    savedId: undefined,
    autoTried: undefined,
  }
}
function declaredPurpose(raw?: string): Purpose | '' {
  const value = raw?.trim().toLowerCase() ?? ''
  if (value === 'chat' || value === 'knowledgeqa') return 'KnowledgeQA'
  if (value === 'embedding') return 'Embedding'
  if (value === 'rerank') return 'Rerank'
  if (value === 'vllm' || value === 'vision') return 'VLLM'
  return ''
}
function inferPurpose(name: string): Purpose {
  if (/rerank|re-rank/i.test(name)) return 'Rerank'
  if (/embed|bge|vector|(?:^|[-_/])e5(?:[-_/]|$)/i.test(name)) return 'Embedding'
  if (/vision|(?:^|[-_/])vl(?:[-_/]|$)|qwen.*vl|llava/i.test(name)) return 'VLLM'
  return 'KnowledgeQA'
}
function takeKey() {
  const input = keyInput.value
  if (!input) return ''
  const value = input.value.trim()
  input.value = ''
  return value
}
function clearKeyInput() {
  if (keyInput.value) keyInput.value.value = ''
}
function preState(target: Target) {
  if (target.type === 'ignore') return { kind: 'muted', text: copy.ignored }
  if (target.type === 'VLLM') return { kind: 'muted', text: copy.vllmUnsupported }
  if (target.checkState === 'checking') return { kind: 'pending', text: copy.checking }
  if (target.checkState === 'failed') return { kind: 'bad', text: target.checkError || copy.checkFailed }
  if (target.checkState === 'passed' && target.checkedSignature === signature(target)) {
    if (target.type === 'Embedding') {
      const issue = dimensionIssue(target)
      if (issue) return { kind: 'bad', text: issue }
      return { kind: 'ok', text: copy.checkedDimension(target.measuredDimension!) }
    }
    return { kind: 'ok', text: copy.checked }
  }
  if (target.checkError) return { kind: 'bad', text: target.checkError }
  if (target.type === 'Embedding') {
    const declared = parseDeclared(target.declaredDimension)
    if (declared.error) return { kind: 'bad', text: declared.error }
    if (validDimension(target.measuredDimension) && declared.value && declared.value !== target.measuredDimension) {
      return { kind: 'bad', text: copy.dimensionMismatch(declared.value, target.measuredDimension) }
    }
    return { kind: 'muted', text: copy.needMeasure }
  }
  return { kind: 'muted', text: copy.unchecked }
}
function saveStateText(target: Target) {
  if (target.saveState === 'saving') return copy.saving
  if (target.saveState === 'saved') {
    if (target.type === 'VLLM') return copy.addedVisual
    if (target.saveError) return `${copy.added} · ${target.saveError}`
    return copy.addedPassed
  }
  if (target.saveState === 'failed') return `${copy.saveFailed}${target.saveError}`
  if (target.saveState === 'unknown') return target.saveError || copy.saveUnknown
  return ''
}
function targetExists(target: Target) {
  return target === manual || candidates.value.includes(target as CandidateRow)
}

async function probeTarget(target: Target, options: { savedOnly?: boolean } = {}) {
  const purpose = target.type
  if (purpose === 'ignore' || purpose === 'VLLM') return
  const rowKey = keyOf(target)
  if (probing.has(rowKey) || saving.value) return
  const modelName = target.name.trim()
  if (!validCandidateID(modelName)) {
    target.checkState = 'failed'
    target.checkError = copy.invalidId
    return
  }
  let key = ''
  if (options.savedOnly) {
    if (!props.connection.key_configured) return
  } else {
    key = takeKey()
    if (!key && !props.connection.key_configured) {
      target.checkError = copy.keyNeeded
      target.checkState = 'idle'
      return
    }
  }
  const sig = signature(target)
  const connectionId = props.connection.id
  const turn = generation
  probing.add(rowKey)
  target.checkState = 'checking'
  target.checkError = ''
  target.checkedSignature = undefined
  target.saveState = 'idle'
  target.saveError = ''
  target.canRetry = false
  if (purpose === 'Embedding') target.measuredDimension = undefined
  try {
    const input: CandidateCheckInput = { provider: props.connection.provider, name: modelName, type: purpose }
    if (key) input.api_key = key
    const result = await bankModelService.checkCandidate(connectionId, input, lifecycle.signal)
    if (!alive(connectionId, turn) || !targetExists(target) || signature(target) !== sig) return
    if (!result.ok) {
      target.checkState = 'failed'
      target.checkError = errorText(result.reason || '', copy.checkRejected, key)
      return
    }
    if (purpose === 'Embedding') {
      if (!validDimension(result.dimension)) {
        target.checkState = 'failed'
        target.checkError = copy.dimensionInvalid
        return
      }
      target.measuredDimension = result.dimension
    }
    target.checkedSignature = sig
    target.checkState = 'passed'
    target.checkError = ''
  } catch (reason) {
    if (!alive(connectionId, turn) || !targetExists(target) || signature(target) !== sig) return
    target.checkState = 'failed'
    target.checkError = errorText(reason, copy.checkFailed, key)
  } finally {
    key = ''
    probing.delete(rowKey)
  }
}

async function runProbeQueue(rows: CandidateRow[], savedOnly: boolean) {
  if (batchChecking.value || saving.value || (savedOnly && !props.connection.key_configured) || !rows.length) return
  batchChecking.value = true
  const connectionId = props.connection.id
  const turn = generation
  try {
    for (const row of rows) {
      if (!alive(connectionId, turn) || !row.selected) continue
      if (existingSame(row) || !isCheckable(row.type)) continue
      await probeTarget(row, { savedOnly })
    }
  } finally {
    if (alive(connectionId, turn)) batchChecking.value = false
  }
}
function autoMeasure(rows: CandidateRow[]) {
  if (!props.connection.key_configured || batchChecking.value || saving.value) return
  const queue = rows.filter(row => row.selected && row.type === 'Embedding' &&
    !existingSame(row) && row.saveState !== 'saved' && row.saveState !== 'unknown' &&
    row.checkState !== 'checking' && row.autoTried !== signature(row) &&
    !(row.checkState === 'passed' && dimensionIssue(row)))
  if (!queue.length) return
  for (const row of queue) row.autoTried = signature(row)
  void runProbeQueue(queue, true)
}
function selectRow(row: CandidateRow, value: boolean) {
  if (busy.value || row.type === 'ignore' || existingSame(row) || row.saveState === 'saved') return
  row.selected = value
  if (value && row.type === 'Embedding') void autoMeasure([row])
}
function selectVisible(kind: 'all' | 'invert') {
  if (busy.value) return
  const rows = visibleCandidates.value.filter(row =>
    row.type !== 'ignore' && !existingSame(row) && row.saveState !== 'saved')
  for (const row of rows) row.selected = kind === 'all' ? true : !row.selected
  void autoMeasure(rows.filter(row => row.selected))
}
function onRowTypeChange(row: CandidateRow, event: Event) {
  if (busy.value || existingSame(row) || row.saveState === 'saved') return
  const value = (event.target as HTMLSelectElement).value as RowPurpose
  row.type = value
  resetTarget(row)
  if (value === 'ignore') row.selected = false
  if (row.selected && value === 'Embedding') void autoMeasure([row])
}
function onDeclaredChanged(row: Target) {
  row.saveState = 'idle'
  row.saveError = ''
  row.canRetry = false
}
async function probeSelected() {
  if (busy.value) return
  if (!props.connection.key_configured) {
    sessionError.value = copy.batchKeyNeeded
    return
  }
  const rows = selectedRows.value.filter(row => isCheckable(row.type) && !isVerified(row) &&
    !(row.type === 'Embedding' && row.checkState === 'passed' && dimensionIssue(row)))
  if (!rows.length) return
  for (const row of rows) row.autoTried = signature(row)
  await runProbeQueue(rows, true)
}

async function fetchModels() {
  if (busy.value || !editable.value) return
  let key = takeKey()
  if (!key && !props.connection.key_configured) {
    sessionError.value = copy.fetchKeyNeeded
    return
  }
  const connectionId = props.connection.id
  const turn = generation
  fetchAttempted.value = true
  fetching.value = true
  sessionError.value = ''
  sessionNotice.value = ''
  try {
    const result: DiscoverResult = await bankModelService.discover(
      connectionId, key ? { api_key: key } : {}, lifecycle.signal)
    if (!alive(connectionId, turn)) return
    truncated.value = result.truncated
    query.value = ''
    const lowerKey = key.toLowerCase()
    const rows: CandidateRow[] = []
    for (const rawName of result.models) {
      const name = rawName.trim()
      if (!validCandidateID(name)) continue
      if (lowerKey && name.toLowerCase().includes(lowerKey)) continue
      const declared = result.purposes[name]
      rows.push(createRow(name, declaredPurpose(declared) || inferPurpose(name)))
    }
    candidates.value = rows
    sessionNotice.value = rows.length ? copy.fetched(rows.length) : ''
    emit('refresh')
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    sessionError.value = errorText(reason, copy.fetchFailed, key)
  } finally {
    key = ''
    if (alive(connectionId, turn)) fetching.value = false
  }
}
function maybeAutoFetch() {
  if (mode.value !== 'fetch' || autoFetchAttempted.value || busy.value) return
  if (!editable.value || !props.connection.key_configured) return
  autoFetchAttempted.value = true
  void fetchModels()
}

async function persistTargets(targets: Target[]) {
  if (busy.value || !editable.value) return
  const prepared: { target: Target; payload: NewConnectionModel }[] = []
  for (const target of targets) {
    if (target.type === 'ignore' || target.saveState === 'saved' || target.saveState === 'saving') continue
    if (target.saveState === 'unknown') {
      target.saveError = copy.saveUnknown
      continue
    }
    if (existingSame(target)) {
      target.saveState = 'failed'
      target.saveError = copy.alreadyExists
      target.canRetry = false
      continue
    }
    if (!validCandidateID(target.name.trim())) {
      target.saveState = 'failed'
      target.saveError = copy.invalidId
      target.canRetry = false
      continue
    }
    if (target.type === 'Embedding' && !isVerified(target)) {
      target.saveState = 'failed'
      target.saveError = dimensionIssue(target) || copy.vectorMustMeasure
      target.canRetry = false
      continue
    }
    const type = target.type as Purpose
    const payload: NewConnectionModel = { name: target.name.trim(), type }
    if (target === manual) {
      if (!manualDisplayValid.value) {
        manual.saveState = 'failed'
        manual.saveError = copy.manualDisplayTooLong
        manual.canRetry = false
        continue
      }
      const displayName = manual.displayName.trim()
      if (displayName) payload.display_name = displayName
    }
    if (type === 'Embedding') payload.dimension = target.measuredDimension!
    prepared.push({ target, payload })
  }
  if (!prepared.length) {
    if (manual.name.trim() && manualDuplicate.value && manual.saveState === 'idle') {
      manual.saveError = copy.manualDuplicate
    }
    return
  }
  let key = takeKey()
  if (!key && !props.connection.key_configured) {
    sessionError.value = copy.saveKeyNeeded
    return
  }
  const connectionId = props.connection.id
  const turn = generation
  saving.value = true
  sessionError.value = ''
  sessionNotice.value = ''
  for (const { target } of prepared) {
    target.saveState = 'saving'
    target.saveError = ''
    target.canRetry = false
  }
  let refreshAfter = false
  try {
    const body: BatchBody = { models: prepared.map(entry => entry.payload) }
    if (key) body.api_key = key
    const response = await bankModelService.createModels(connectionId, body, lifecycle.signal)
    if (!alive(connectionId, turn)) return
    refreshAfter = true
    const queues = new Map<string, CreateModelResultItem[]>()
    for (const item of response.results) {
      const queue = queues.get(item.name) ?? []
      queue.push(item)
      queues.set(item.name, queue)
    }
    const savedNow: { target: Target; id: string; type: Purpose }[] = []
    let failedCount = 0
    for (const { target, payload } of prepared) {
      const item = queues.get(payload.name)?.shift()
      if (!item) {
        target.saveState = 'unknown'
        target.saveError = copy.saveUnknown
        failedCount++
        continue
      }
      if (!item.ok || !item.id) {
        target.saveState = item.ok ? 'unknown' : 'failed'
        target.saveError = item.ok ? copy.saveUnknown : errorText(item.error || '', copy.saveRejected, key)
        target.canRetry = !item.ok
        failedCount++
        continue
      }
      target.savedId = item.id
      target.saveState = 'saved'
      target.saveError = ''
      target.canRetry = false
      if ('selected' in target) (target as CandidateRow).selected = false
      savedNow.push({ target, id: item.id, type: payload.type })
    }
    key = ''
    for (const saved of savedNow) {
      if (saved.type === 'VLLM') continue
      try {
        const check = await bankModelService.checkModel(saved.id, lifecycle.signal)
        if (!alive(connectionId, turn)) return
        saved.target.saveState = 'saved'
        saved.target.saveError = check.ok ? '' : copy.autoCheckNotPassed
      } catch (reason) {
        if (!alive(connectionId, turn)) return
        saved.target.saveState = 'saved'
        saved.target.saveError = copy.autoCheckFailed(errorText(reason, copy.autoCheckFallback, key))
      }
    }
    if (!alive(connectionId, turn)) return
    sessionNotice.value = copy.saveSummary(savedNow.length, failedCount)
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const status = statusOf(reason)
    const rejected = typeof status === 'number' && status >= 400 && status < 500
    refreshAfter = !rejected
    for (const { target } of prepared) {
      target.saveState = rejected ? 'failed' : 'unknown'
      target.saveError = rejected
        ? errorText(reason, copy.saveRejected, key)
        : `${copy.saveUnknown} ${errorText(reason, '', key)}`.trim()
      target.canRetry = rejected
    }
    sessionError.value = rejected ? '' : copy.saveUnknown
  } finally {
    key = ''
    if (alive(connectionId, turn)) {
      saving.value = false
      if (refreshAfter) emit('refresh')
    }
  }
}

function saveSelected() {
  if (!canSaveSelection.value) return
  void persistTargets(selectedRows.value)
}
function retryFailed() {
  if (!retryRows.value.length) return
  void persistTargets(retryRows.value)
}
function saveManual() {
  if (!canSaveManual.value) return
  void persistTargets([manual])
}
function onManualIdentityChange() {
  resetTarget(manual)
  if (manual.type === 'Embedding' && validCandidateID(manual.name.trim()) && props.connection.key_configured) {
    void probeTarget(manual, { savedOnly: true })
  }
}
function onManualDeclaredInput() {
  onDeclaredChanged(manual)
}
function setMode(value: 'fetch' | 'manual') {
  if (busy.value) return
  mode.value = value
  if (value === 'fetch') maybeAutoFetch()
}
function requestClose() {
  if (saving.value) return
  generation++
  lifecycle.abort()
  clearKeyInput()
  emit('close')
}
function resetSession() {
  generation++
  lifecycle.abort()
  lifecycle = new AbortController()
  probing.clear()
  candidates.value = []
  truncated.value = false
  query.value = ''
  fetching.value = false
  saving.value = false
  batchChecking.value = false
  fetchAttempted.value = false
  autoFetchAttempted.value = false
  sessionError.value = ''
  sessionNotice.value = ''
  clearKeyInput()
  resetManual()
}
function reconcileUnknown() {
  let changed = false
  for (const row of candidates.value) {
    if (row.saveState !== 'unknown') continue
    changed = true
    if (existingSame(row)) {
      row.saveState = 'saved'
      row.saveError = copy.existsNeedsCheck
      row.canRetry = false
      row.selected = false
    } else {
      row.saveState = 'idle'
      row.saveError = ''
      row.canRetry = false
    }
  }
  if (manual.saveState === 'unknown') {
    changed = true
    const exists = !!manual.name.trim() && existingSame(manual)
    manual.saveState = exists ? 'saved' : 'idle'
    manual.saveError = exists ? copy.existsNeedsCheck : ''
    manual.canRetry = false
  }
  if (changed) sessionError.value = ''
}

watch(() => props.connection.id, resetSession)
watch(() => props.connection.models, reconcileUnknown, { deep: true })
onMounted(maybeAutoFetch)
onBeforeUnmount(() => {
  generation++
  lifecycle.abort()
  clearKeyInput()
})
</script>

<template>
  <SettingDrawer :visible="true" :title="copy.title" :description="description" width="680px" :resizable="false"
    :z-index="2300" :cancel-disabled="saving" :close-on-overlay-click="!saving" :close-on-esc-keydown="!saving"
    @update:visible="(value: boolean) => { if (!value) requestClose() }">
    <div class="fetch-panel">
      <section class="key-box">
        <p class="key-status">
          <t-icon :name="connection.key_configured ? 'lock-on' : 'info-circle'" size="15px" aria-hidden="true" />
          <span>{{ connection.key_configured ? copy.storedKey : copy.noStoredKey }}</span>
        </p>
        <label class="field">
          <span>{{ copy.tempKey }}</span>
          <input ref="keyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
            :placeholder="connection.key_configured ? copy.tempKeySavedPlaceholder : copy.tempKeyRequiredPlaceholder"
            :disabled="!editable || saving" />
        </label>
        <p class="hint">{{ copy.keyHint }}</p>
        <p v-if="!editable" class="warning" role="status">{{ copy.localReadOnly }}</p>
      </section>

      <div class="tabs" role="tablist" :aria-label="copy.title">
        <button type="button" role="tab" :aria-selected="mode === 'fetch'" :class="{ active: mode === 'fetch' }"
          :disabled="busy" @click="setMode('fetch')">{{ copy.tabFetch }}</button>
        <button type="button" role="tab" :aria-selected="mode === 'manual'" :class="{ active: mode === 'manual' }"
          :disabled="busy" @click="setMode('manual')">{{ copy.tabManual }}</button>
      </div>

      <p v-if="sessionError" class="error-box" role="alert">{{ sessionError }}</p>
      <p v-else-if="sessionNotice" class="notice" role="status">{{ sessionNotice }}</p>

      <section v-if="mode === 'fetch'" class="tab-body" role="tabpanel">
        <div class="fetch-tools">
          <label class="search">
            <t-icon name="search" size="15px" aria-hidden="true" />
            <input v-model="query" type="search" :placeholder="copy.searchPlaceholder" :aria-label="copy.searchPlaceholder"
              :disabled="busy || !candidates.length" />
          </label>
          <button type="button" class="primary-btn" :disabled="!editable || busy" @click="fetchModels">
            {{ fetching ? copy.fetching : copy.fetch }}
          </button>
        </div>
        <template v-if="candidates.length">
          <div class="list-tools">
            <span>{{ copy.selectedCount(selectedRows.length, candidates.length) }}</span>
            <button type="button" :disabled="busy || !selectableVisibleCount" @click="selectVisible('all')">{{ copy.selectAll }}</button>
            <button type="button" :disabled="busy || !selectableVisibleCount" @click="selectVisible('invert')">{{ copy.invert }}</button>
            <button v-if="retryRows.length" type="button" class="retry-btn" :disabled="busy"
              @click="retryFailed">{{ copy.retryFailed(retryRows.length) }}</button>
            <button type="button" :disabled="busy || !connection.key_configured"
              :title="connection.key_configured ? undefined : copy.batchKeyNeeded"
              @click="probeSelected">{{ batchChecking ? copy.checking : copy.checkSelected }}</button>
          </div>
          <p v-if="!connection.key_configured" class="hint">{{ copy.batchKeyNeeded }}</p>
          <p v-if="truncated" class="hint">{{ copy.truncated }}</p>
          <ul class="candidate-list">
            <li v-if="!visibleCandidates.length" class="empty-row">{{ copy.noMatch }}</li>
            <li v-for="row in visibleCandidates" :key="row.key" class="candidate"
              :class="{ selected: row.selected, existing: existingSame(row), saving: row.saveState === 'saving' }">
              <div class="candidate-head">
                <label class="candidate-main">
                  <input type="checkbox" :checked="row.selected" :disabled="busy || row.type === 'ignore' ||
                    existingSame(row) || row.saveState === 'saved'" @change="selectRow(row, ($event.target as HTMLInputElement).checked)" />
                  <BankModelIcon :provider="connection.provider" :model="row.name" :size="18" />
                  <span class="candidate-name">{{ row.name }}
                    <small v-if="isExistingOtherOnly(row)">{{ copy.sameNameOther }}</small>
                  </span>
                </label>
                <span v-if="isAddedRow(row)" class="badge">{{ copy.added }}</span>
                <select v-else :value="row.type" :disabled="busy || !editable" :aria-label="copy.purposeAria(row.name)"
                  @change="onRowTypeChange(row, $event)">
                  <option v-for="option in copy.purposes" :key="option.value" :value="option.value">{{ option.label }}</option>
                </select>
              </div>
              <div class="candidate-controls">
                <template v-if="row.type === 'Embedding' && !isAddedRow(row)">
                  <label class="declared">
                    <span>{{ copy.declaredDimension }}</span>
                    <input :value="row.declaredDimension" type="text" inputmode="numeric" :placeholder="copy.declaredPlaceholder"
                      :aria-label="copy.declaredAria(row.name)" :disabled="busy || !editable"
                      @input="row.declaredDimension = ($event.target as HTMLInputElement).value; onDeclaredChanged(row)" />
                  </label>
                  <span v-if="row.measuredDimension" class="dimension-tag">{{ copy.dimensionLabel(row.measuredDimension) }}</span>
                </template>
                <button v-if="!isAddedRow(row) && isCheckable(row.type)" type="button"
                  class="small-btn" :disabled="!editable || busy"
                  @click="probeTarget(row)">
                  {{ row.type === 'Embedding' ? copy.measure : copy.check }}
                </button>
              </div>
              <p v-if="row.saveState === 'saved'" class="done-state" role="status">{{ saveStateText(row) }}</p>
              <p v-else-if="row.saveState !== 'idle'" :class="['state-line', row.saveState]" role="status">
                {{ saveStateText(row) }}
                <button v-if="row.saveState === 'unknown'" type="button" class="inline-btn" :disabled="busy"
                  @click="emit('refresh')">{{ copy.refreshCheck }}</button>
              </p>
              <p v-if="!isAddedRow(row) && row.saveState !== 'saved'" :class="['state-line', preState(row).kind]"
                role="status">{{ preState(row).text }}</p>
            </li>
          </ul>
        </template>
        <p v-else-if="!sessionError" class="empty-state">
          {{ fetching ? copy.fetchingHint : !fetchAttempted
            ? (connection.key_configured ? copy.fetchPending : copy.fetchNeedsKey)
            : copy.noFetched }}
        </p>
      </section>

      <section v-else class="tab-body manual" role="tabpanel">
        <h4>{{ copy.manualTitle }}</h4>
        <p class="hint">{{ copy.manualHint }}</p>
        <label class="field">
          <span>{{ copy.modelId }}</span>
          <input v-model="manual.name" type="text" maxlength="100" spellcheck="false" autocomplete="off"
            :placeholder="copy.modelIdPlaceholder" :disabled="!editable || busy"
            @input="resetTarget(manual)" @change="onManualIdentityChange" />
        </label>
        <label class="field">
          <span>{{ copy.displayName }}</span>
          <input v-model="manual.displayName" type="text" maxlength="255" :placeholder="copy.displayNamePlaceholder"
            :disabled="!editable || busy" />
        </label>
        <div class="field-grid">
          <label class="field">
            <span>{{ copy.purpose }}</span>
            <select v-model="manual.type" :disabled="!editable || busy" @change="onManualIdentityChange">
              <option v-for="option in manualPurposes" :key="option.value"
                :value="option.value">{{ option.label }}</option>
            </select>
          </label>
          <label v-if="manual.type === 'Embedding'" class="field">
            <span>{{ copy.declaredDimension }}</span>
            <input v-model="manual.declaredDimension" type="text" inputmode="numeric" :placeholder="copy.declaredPlaceholder"
              :disabled="!editable || busy" @input="onManualDeclaredInput" />
          </label>
        </div>
        <p v-if="manualDuplicate" class="warning" role="status">{{ copy.manualDuplicate }}</p>
        <div class="manual-actions">
          <button v-if="isCheckable(manual.type)" type="button" class="secondary-btn" :disabled="!editable || busy"
            @click="probeTarget(manual)">
            {{ manual.type === 'Embedding' ? copy.measure : copy.check }}
          </button>
          <span v-if="manual.measuredDimension" class="dimension-tag">{{ copy.dimensionLabel(manual.measuredDimension) }}</span>
        </div>
        <p v-if="manual.saveState !== 'idle'" :class="['state-line', manual.saveState]" role="status">
          {{ saveStateText(manual) }}
          <button v-if="manual.saveState === 'unknown'" type="button" class="inline-btn" :disabled="busy"
            @click="emit('refresh')">{{ copy.refreshCheck }}</button>
        </p>
        <p :class="['state-line', preState(manual).kind]" role="status">{{ preState(manual).text }}</p>
      </section>
    </div>

    <template #footer-extra>
      <p v-if="mode === 'fetch' && selectedRows.length && !busy" class="hint">
        {{ canSaveSelection ? copy.partialHint : copy.selectionIncomplete }}
      </p>
    </template>
    <template #footer-right>
      <button type="button" class="secondary-btn" :disabled="saving" @click="requestClose">
        {{ saving ? copy.cancel : copy.close }}
      </button>
      <button v-if="mode === 'fetch'" type="button" class="primary-btn" :disabled="!editable || busy || !canSaveSelection"
        @click="saveSelected">
        {{ saving ? copy.saving : copy.saveSelected(saveableSelectedRows.length) }}
      </button>
      <button v-else type="button" class="primary-btn" :disabled="!editable || busy || !canSaveManual"
        @click="saveManual">
        {{ saving ? copy.saving : manual.saveState === 'failed' && manual.canRetry ? copy.retryOne : copy.saveOne }}
      </button>
    </template>
  </SettingDrawer>
</template>

<style scoped>
.fetch-panel {
  container-type: inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-3);
  color: var(--app-ink);
  font-size: var(--app-text-sm);
  line-height: 1.55;
}
.key-box,
.tab-body {
  display: grid;
  gap: var(--app-space-2);
  padding: var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-xl);
  background: var(--app-surface);
}
.tab-body { background: var(--app-bg); }
.key-status,
.candidate-head,
.candidate-main,
.candidate-controls,
.fetch-tools,
.list-tools,
.tabs,
.manual-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.key-status { margin: 0; color: var(--app-ink); }
.candidate-main { flex: 1; align-items: flex-start; cursor: pointer; }
.candidate-name { min-width: 0; overflow-wrap: anywhere; font-weight: 500; }
.candidate-name small { display: block; color: var(--app-ink-2); font-size: var(--app-text-sm); }
.tabs { border-bottom: 1px solid var(--app-line); gap: 0; }
.tabs button {
  padding: var(--app-space-2) var(--app-space-3);
  border: 0;
  border-bottom: 2px solid transparent;
  background: none;
  color: var(--app-ink-2);
  font: inherit;
  font-weight: 500;
  cursor: pointer;
}
.tabs button.active { color: var(--app-ink); border-bottom-color: var(--app-ink); }
.fetch-tools { flex-wrap: wrap; }
.search {
  flex: 1 1 180px;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-height: 34px;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-bg);
  color: var(--app-ink-2);
}
.search input { border: 0; padding: 0; min-height: 30px; background: transparent; }
.list-tools { flex-wrap: wrap; color: var(--app-ink-2); }
.list-tools > span { margin-right: auto; }
.field { display: grid; gap: var(--app-space-1); min-width: 0; color: var(--app-ink-2); }
.field > span { color: var(--app-ink); font-weight: 500; }
.field-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--app-space-3); }
input:not([type=checkbox]),
select,
textarea {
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
select { cursor: pointer; }
input:disabled,
select:disabled,
button:disabled { opacity: .55; cursor: default; }
input:focus-visible,
select:focus-visible,
button:focus-visible { outline: 2px solid var(--app-ink); outline-offset: 2px; }
.primary-btn,
.secondary-btn,
.small-btn,
.inline-btn,
.list-tools button {
  min-height: 32px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-bg);
  color: var(--app-ink);
  font: inherit;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
}
.primary-btn { background: var(--app-ink); border-color: var(--app-ink); color: var(--app-bg); }
.small-btn,
.inline-btn,
.list-tools button { min-height: 28px; padding-inline: var(--app-space-2); }
.inline-btn { margin-left: var(--app-space-1); }
.list-tools .retry-btn { border-color: var(--app-status-pending); color: var(--app-status-pending); }
.hint,
.muted,
.empty-state,
.warning,
.notice,
.error-box,
.done-state,
.state-line {
  margin: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.warning,
.notice,
.error-box {
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-md);
}
.warning {
  background: var(--app-status-pending-bg);
  color: var(--app-status-pending);
}
.notice { background: var(--app-surface); }
.error-box {
  background: var(--app-status-danger-bg);
  color: var(--app-status-danger);
}
.done-state { color: var(--app-status-ok); font-weight: 500; }
.state-line.ok { color: var(--app-status-ok); }
.state-line.bad,
.state-line.failed,
.state-line.unknown { color: var(--app-status-pending); }
.state-line.pending { color: var(--app-status-pending); }
.candidate-list {
  display: grid;
  gap: var(--app-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
  max-height: min(44vh, 460px);
  overflow-y: auto;
}
.candidate {
  display: grid;
  gap: var(--app-space-2);
  padding: var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-bg);
}
.candidate.selected { border-color: var(--app-line-strong); background: var(--app-surface); }
.candidate.existing { opacity: .78; }
.candidate input[type=checkbox] {
  flex: none;
  width: 16px;
  height: 16px;
  margin: 2px 0 0;
  accent-color: var(--app-ink);
}
.candidate select { width: auto; min-width: 110px; }
.candidate-head { align-items: flex-start; flex-wrap: wrap; }
.candidate-controls { flex-wrap: wrap; margin-left: 24px; }
.declared { display: flex; align-items: center; gap: var(--app-space-2); color: var(--app-ink-2); }
.declared input { width: 78px; min-width: 0; }
.dimension-tag,
.badge {
  display: inline-flex;
  align-items: center;
  padding: 2px var(--app-space-2);
  border-radius: var(--app-radius-pill);
  background: var(--app-sidebar);
  color: var(--app-ink);
  font-size: var(--app-text-xs);
  white-space: nowrap;
}
.empty-row,
.empty-state { padding: var(--app-space-4); text-align: center; }
.manual { gap: var(--app-space-3); }
.manual h4 { margin: 0; font-size: var(--app-text-base); }
@container (max-width: 520px) {
  .field-grid { grid-template-columns: minmax(0, 1fr); }
  .candidate-head { display: grid; grid-template-columns: minmax(0, 1fr); }
  .candidate-head select { width: 100%; }
  .candidate-controls { margin-left: 0; }
}
</style>
