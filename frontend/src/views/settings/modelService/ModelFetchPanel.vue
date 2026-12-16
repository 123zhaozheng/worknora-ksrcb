<script setup lang="ts">
import AppTabs from '@/components/AppTabs.vue'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import ModelTypeBadge from './ModelTypeBadge.vue'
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
const { t } = useI18n()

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
const connectionName = computed(() => props.connection.display_name.trim() || props.connection.provider ||
  t('modelSettings.service.fetch.fallbackConnectionName'))
const visibleCandidates = computed(() => {
  const keyword = query.value.trim().toLowerCase()
  return keyword ? candidates.value.filter(row => row.name.toLowerCase().includes(keyword)) : candidates.value
})
const selectedRows = computed(() => candidates.value.filter(row =>
  row.selected && row.type !== 'ignore' && !existingSame(row) && row.saveState !== 'saved'))
const retryRows = computed(() => candidates.value.filter(row => row.saveState === 'failed' && row.canRetry))
const saveableSelectedRows = computed(() => selectedRows.value.filter(canAttemptSave))
const canSaveSelection = computed(() => saveableSelectedRows.value.length > 0)
const probeTargets = computed(() => selectedRows.value.filter(row => isCheckable(row.type) && !isVerified(row) &&
  !(row.type === 'Embedding' && row.checkState === 'passed' && dimensionIssue(row))))
const canSaveManual = computed(() => canAttemptSave(manual) && !manualDuplicate.value && manualDisplayValid.value)
const manualPrecheckVisible = computed(() => manual.saveState === 'idle' || manual.saveState === 'failed' ||
  manual.saveState === 'unknown')
const manualDuplicate = computed(() => manualPrecheckVisible.value && !!manual.name.trim() && props.connection.models.some(model =>
  model.name === manual.name.trim() && model.type === manual.type))
const manualDisplayValid = computed(() => manual.displayName.trim().length <= 255)
const purposeOptions = computed(() => [
  { value: 'KnowledgeQA' as const, label: t('modelSettings.service.common.types.qa') },
  { value: 'Embedding' as const, label: t('modelSettings.service.common.types.embedding') },
  { value: 'Rerank' as const, label: t('modelSettings.service.common.types.rerank') },
  { value: 'VLLM' as const, label: t('modelSettings.service.common.types.vision') },
  { value: 'ignore' as const, label: t('modelSettings.service.fetch.ignore') },
])
const manualPurposes = computed(() => purposeOptions.value.filter(option => option.value !== 'ignore'))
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
function isCheckable(type: RowPurpose): type is Purpose {
  return type !== 'ignore'
}
function validDimension(value?: number): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= 128 && value <= 4096
}
function parseDeclared(raw: string): { value?: number; error?: string } {
  const text = raw.trim()
  if (!text) return {}
  if (!/^\d+$/.test(text)) return { error: t('modelSettings.service.fetch.dimensionRange') }
  const value = Number(text)
  return validDimension(value) ? { value } : { error: t('modelSettings.service.fetch.dimensionRange') }
}
function dimensionIssue(target: Target) {
  if (target.type !== 'Embedding') return ''
  const declared = parseDeclared(target.declaredDimension)
  if (declared.error) return declared.error
  if (!validDimension(target.measuredDimension)) return t('modelSettings.service.fetch.dimensionNeeded')
  if (declared.value && declared.value !== target.measuredDimension) {
    return t('modelSettings.service.fetch.dimensionMismatch', {
      declared: declared.value,
      measured: target.measuredDimension,
    })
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
  if (target.type === 'ignore') return { kind: 'muted', text: t('modelSettings.service.fetch.ignored') }
  if (target.checkState === 'checking') return { kind: 'pending', text: t('modelSettings.service.common.checks.checking') }
  if (target.checkState === 'failed') {
    return { kind: 'bad', text: target.checkError || t('modelSettings.service.common.checks.failed') }
  }
  if (target.checkState === 'passed' && target.checkedSignature === signature(target)) {
    if (target.type === 'Embedding') {
      const issue = dimensionIssue(target)
      if (issue) return { kind: 'bad', text: issue }
      return { kind: 'ok', text: t('modelSettings.service.fetch.checkedDimension', { value: target.measuredDimension! }) }
    }
    return { kind: 'ok', text: t('modelSettings.service.common.checks.passed') }
  }
  if (target.checkError) return { kind: 'bad', text: target.checkError }
  if (target.type === 'Embedding') {
    const declared = parseDeclared(target.declaredDimension)
    if (declared.error) return { kind: 'bad', text: declared.error }
    if (validDimension(target.measuredDimension) && declared.value && declared.value !== target.measuredDimension) {
      return {
        kind: 'bad',
        text: t('modelSettings.service.fetch.dimensionMismatch', {
          declared: declared.value,
          measured: target.measuredDimension,
        }),
      }
    }
    return { kind: 'muted', text: t('modelSettings.service.fetch.needMeasure') }
  }
  return { kind: 'muted', text: t('modelSettings.service.common.checks.unchecked') }
}
function saveStateText(target: Target) {
  if (target.saveState === 'saving') return t('modelSettings.service.fetch.saving')
  if (target.saveState === 'saved') {
    if (target.saveError) return t('modelSettings.service.fetch.addedWithDetail', { detail: target.saveError })
    return t('modelSettings.service.fetch.addedPassed')
  }
  if (target.saveState === 'failed') {
    return t('modelSettings.service.fetch.saveFailed', { reason: target.saveError })
  }
  if (target.saveState === 'unknown') return target.saveError || t('modelSettings.service.fetch.saveUnknown')
  return ''
}
function targetExists(target: Target) {
  return target === manual || candidates.value.includes(target as CandidateRow)
}

async function probeTarget(target: Target, options: { savedOnly?: boolean } = {}) {
  const purpose = target.type
  if (purpose === 'ignore') return
  const rowKey = keyOf(target)
  if (probing.has(rowKey) || saving.value) return
  const modelName = target.name.trim()
  if (!validCandidateID(modelName)) {
    target.checkState = 'failed'
    target.checkError = t('modelSettings.service.common.invalidModelId')
    return
  }
  let key = ''
  if (options.savedOnly) {
    if (!props.connection.key_configured) return
  } else {
    key = takeKey()
    if (!key && !props.connection.key_configured) {
      target.checkError = t('modelSettings.service.fetch.keyNeededToCheck')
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
      target.checkError = errorText(result.reason || '', t('modelSettings.service.fetch.checkRejected'), key)
      return
    }
    if (purpose === 'Embedding') {
      if (!validDimension(result.dimension)) {
        target.checkState = 'failed'
        target.checkError = t('modelSettings.service.fetch.dimensionInvalid')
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
    target.checkError = errorText(reason, t('modelSettings.service.common.checks.failed'), key)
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
    sessionError.value = t('modelSettings.service.fetch.batchKeyNeeded')
    return
  }
  const rows = probeTargets.value
  if (!rows.length) return
  for (const row of rows) row.autoTried = signature(row)
  await runProbeQueue(rows, true)
}

async function fetchModels() {
  if (busy.value || !editable.value) return
  let key = takeKey()
  if (!key && !props.connection.key_configured) {
    sessionError.value = t('modelSettings.service.fetch.keyNeededToFetch')
    return
  }
  const connectionId = props.connection.id
  const turn = generation
  fetchAttempted.value = true
  fetching.value = true
  sessionError.value = ''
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
    if (rows.length) MessagePlugin.success(t('modelSettings.service.fetch.fetched', { count: rows.length }))
    emit('refresh')
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const detail = errorText(reason, t('modelSettings.service.common.retryLater'), key)
    sessionError.value = t('modelSettings.service.fetch.fetchFailed', { reason: detail })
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
      target.saveError = t('modelSettings.service.fetch.saveUnknown')
      continue
    }
    if (existingSame(target)) {
      target.saveState = 'failed'
      target.saveError = t('modelSettings.service.fetch.alreadyExists')
      target.canRetry = false
      continue
    }
    if (!validCandidateID(target.name.trim())) {
      target.saveState = 'failed'
      target.saveError = t('modelSettings.service.common.invalidModelId')
      target.canRetry = false
      continue
    }
    if (target.type === 'Embedding' && !isVerified(target)) {
      target.saveState = 'failed'
      target.saveError = dimensionIssue(target) || t('modelSettings.service.fetch.vectorMustMeasure')
      target.canRetry = false
      continue
    }
    const type = target.type as Purpose
    const payload: NewConnectionModel = { name: target.name.trim(), type }
    if (target === manual) {
      if (!manualDisplayValid.value) {
        manual.saveState = 'failed'
        manual.saveError = t('modelSettings.service.common.displayNameTooLong')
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
      manual.saveError = t('modelSettings.service.fetch.manualDuplicate')
    }
    return
  }
  let key = takeKey()
  if (!key && !props.connection.key_configured) {
    sessionError.value = t('modelSettings.service.fetch.keyNeededToSave')
    return
  }
  const connectionId = props.connection.id
  const turn = generation
  saving.value = true
  sessionError.value = ''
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
    const savedNow: { target: Target; id: string }[] = []
    let failedCount = 0
    for (const { target, payload } of prepared) {
      const item = queues.get(payload.name)?.shift()
      if (!item) {
        target.saveState = 'unknown'
        target.saveError = t('modelSettings.service.fetch.saveUnknown')
        failedCount++
        continue
      }
      if (!item.ok || !item.id) {
        target.saveState = item.ok ? 'unknown' : 'failed'
        target.saveError = item.ok
          ? t('modelSettings.service.fetch.saveUnknown')
          : errorText(item.error || '', t('modelSettings.service.fetch.saveRejected'), key)
        target.canRetry = !item.ok
        failedCount++
        continue
      }
      target.savedId = item.id
      target.saveError = ''
      target.canRetry = false
      if ('selected' in target) (target as CandidateRow).selected = false
      savedNow.push({ target, id: item.id })
    }
    key = ''
    for (const saved of savedNow) {
      try {
        const check = await bankModelService.checkModel(saved.id, lifecycle.signal)
        if (!alive(connectionId, turn)) return
        saved.target.saveState = 'saved'
        saved.target.saveError = check.ok ? '' : t('modelSettings.service.fetch.autoCheckNotPassed')
      } catch (reason) {
        if (!alive(connectionId, turn)) return
        saved.target.saveState = 'saved'
        const detail = errorText(reason, t('modelSettings.service.fetch.autoCheckFallback'), key)
        saved.target.saveError = t('modelSettings.service.fetch.autoCheckFailed', { reason: detail })
      }
    }
    if (!alive(connectionId, turn)) return
    const unchecked = savedNow.filter(item => item.target.saveError).length
    const counts = { ok: savedNow.length, failed: failedCount, unchecked }
    const summary = unchecked
      ? t('modelSettings.service.fetch.saveWithCheckIssues', counts)
      : t('modelSettings.service.fetch.saveSummary', counts)
    if (!savedNow.length) MessagePlugin.error(summary)
    else if (failedCount || unchecked) MessagePlugin.warning(summary)
    else MessagePlugin.success(summary)
  } catch (reason) {
    if (!alive(connectionId, turn)) return
    const status = statusOf(reason)
    const rejected = typeof status === 'number' && status >= 400 && status < 500
    refreshAfter = !rejected
    const detail = errorText(reason, rejected ? t('modelSettings.service.fetch.saveRejected') : '', key)
    for (const { target } of prepared) {
      target.saveState = rejected ? 'failed' : 'unknown'
      target.saveError = rejected
        ? detail
        : detail
          ? t('modelSettings.service.fetch.saveUnknownWithReason', { reason: detail })
          : t('modelSettings.service.fetch.saveUnknown')
      target.canRetry = rejected
    }
    sessionError.value = rejected ? '' : t('modelSettings.service.fetch.saveUnknown')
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
      row.saveError = t('modelSettings.service.fetch.existsNeedsCheck')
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
    manual.saveError = exists ? t('modelSettings.service.fetch.existsNeedsCheck') : ''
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
  <SettingDrawer class="bank-config-drawer" :visible="true" :title="$t('modelSettings.service.fetch.title')" :description="connectionName"
    width="680px" :resizable="false"
    :z-index="2300" :cancel-disabled="saving" :close-on-overlay-click="!saving" :close-on-esc-keydown="!saving"
    @update:visible="(value: boolean) => { if (!value) requestClose() }">
    <div class="fetch-panel">
      <section class="key-box">
        <p class="key-status">
          <KxzIcon :name="connection.key_configured ? 'lock-on' : 'info-circle'" size="15px" aria-hidden="true" />
          <span>
            {{ connection.key_configured
              ? $t('modelSettings.service.fetch.storedKey')
              : $t('modelSettings.service.fetch.noStoredKey') }}
          </span>
        </p>
        <label class="field">
          <span>{{ $t('modelSettings.service.common.currentApiKey') }}</span>
          <input ref="keyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
            :placeholder="connection.key_configured
              ? $t('modelSettings.service.fetch.keySavedPlaceholder')
              : $t('modelSettings.service.fetch.keyPlaceholder')"
            :disabled="!editable || saving" />
        </label>
        <p class="hint">{{ $t('modelSettings.service.fetch.keyHint') }}</p>
        <p v-if="!editable" class="warning" role="status">{{ $t('modelSettings.service.fetch.localReadOnly') }}</p>
      </section>

      <AppTabs panel-id="fetch-models" :label="$t('modelSettings.service.fetch.title')" :disabled="busy"
        :value="mode" @change="setMode" :items="[
          { value: 'fetch' as const, label: $t('modelSettings.service.fetch.title') },
          { value: 'manual' as const, label: $t('modelSettings.service.fetch.tabManual') }
        ]" />

      <p v-if="sessionError" class="error-box" role="alert">{{ sessionError }}</p>

      <section v-if="mode === 'fetch'" class="tab-body" id="fetch-models" role="tabpanel" aria-labelledby="fetch-models-tab-fetch">
        <div class="fetch-tools">
          <label class="search">
            <KxzIcon name="search" size="15px" aria-hidden="true" />
            <input v-model="query" type="search"
              :placeholder="$t('modelSettings.service.fetch.searchPlaceholder')"
              :aria-label="$t('modelSettings.service.fetch.searchPlaceholder')"
              :disabled="busy || !candidates.length" />
          </label>
          <button type="button" class="primary-btn" :disabled="!editable || busy" @click="fetchModels">
            {{ fetching ? $t('modelSettings.service.fetch.fetching') : $t('modelSettings.service.fetch.title') }}
          </button>
        </div>
        <template v-if="candidates.length">
          <div class="list-tools">
            <span>{{ $t('modelSettings.service.fetch.selectedCount', {
              selected: selectedRows.length, total: candidates.length
            }) }}</span>
            <button type="button" :disabled="busy || !selectableVisibleCount" @click="selectVisible('all')">
              {{ $t('modelSettings.service.fetch.selectAll') }}
            </button>
            <button type="button" :disabled="busy || !selectableVisibleCount" @click="selectVisible('invert')">
              {{ $t('modelSettings.service.fetch.invert') }}
            </button>
            <button v-if="retryRows.length" type="button" class="retry-btn" :disabled="busy"
              @click="retryFailed">{{ $t('modelSettings.service.fetch.retryFailed', { count: retryRows.length }) }}</button>
            <button type="button" :disabled="busy || !connection.key_configured || !probeTargets.length"
              :title="connection.key_configured ? undefined : $t('modelSettings.service.fetch.batchKeyNeeded')"
              @click="probeSelected">
              {{ batchChecking
                ? $t('modelSettings.service.common.checks.checking')
                : $t('modelSettings.service.fetch.checkSelected') }}
            </button>
          </div>
          <p v-if="!connection.key_configured" class="hint">{{ $t('modelSettings.service.fetch.batchKeyNeeded') }}</p>
          <p v-if="truncated" class="hint">{{ $t('modelSettings.service.fetch.truncated') }}</p>
          <ul class="candidate-list">
            <li v-if="!visibleCandidates.length" class="empty-row">{{ $t('modelSettings.service.fetch.noMatch') }}</li>
            <li v-for="row in visibleCandidates" :key="row.key" class="candidate"
              :class="{ selected: row.selected, existing: existingSame(row), added: isAddedRow(row),
                saving: row.saveState === 'saving', ignored: row.type === 'ignore' }">
              <div class="candidate-head">
                <label class="candidate-main">
                  <input type="checkbox" :checked="row.selected" :disabled="busy || row.type === 'ignore' ||
                    existingSame(row) || row.saveState === 'saved'" @change="selectRow(row, ($event.target as HTMLInputElement).checked)" />
                  <span class="model-mark" aria-hidden="true">
                    <BankModelIcon :provider="connection.provider" :model="row.name" family :size="20" />
                  </span>
                  <span class="candidate-name" :title="row.name">{{ row.name }}</span>
                </label>
                <div v-if="isAddedRow(row)" class="added-purpose">
                  <ModelTypeBadge v-if="isCheckable(row.type)" :type="row.type" />
                  <span class="badge">{{ $t('modelSettings.service.fetch.added') }}</span>
                </div>
                <span v-else class="purpose-select" :class="{ disabled: busy || !editable }">
                  <span class="purpose-icon" aria-hidden="true">
                    <ModelTypeBadge v-if="isCheckable(row.type)" :type="row.type" icon-only />
                    <KxzIcon v-else name="browse-off" size="15px" aria-hidden="true" />
                  </span>
                  <select :value="row.type" :disabled="busy || !editable"
                    :aria-label="$t('modelSettings.service.fetch.purposeAria', { name: row.name })"
                    @change="onRowTypeChange(row, $event)">
                    <option v-for="option in purposeOptions" :key="option.value" :value="option.value">{{ option.label }}</option>
                  </select>
                </span>
                <button v-if="!isAddedRow(row) && isCheckable(row.type)" type="button"
                  class="small-btn candidate-action" :disabled="!editable || busy"
                  @click="probeTarget(row)">
                  {{ row.type === 'Embedding'
                    ? $t('modelSettings.service.fetch.measure')
                    : $t('modelSettings.service.common.checks.check') }}
                </button>
              </div>
              <div v-if="!isAddedRow(row) || row.saveState !== 'idle'" class="candidate-details">
                <small v-if="isExistingOtherOnly(row)" class="candidate-note">
                  {{ $t('modelSettings.service.fetch.sameNameOther') }}
                </small>
                <template v-if="row.type === 'Embedding' && !isAddedRow(row)">
                  <label class="declared">
                    <span>{{ $t('modelSettings.service.fetch.declaredDimension') }}</span>
                    <input :value="row.declaredDimension" type="text" inputmode="numeric"
                      :placeholder="$t('modelSettings.service.fetch.declaredPlaceholder')"
                      :aria-label="$t('modelSettings.service.fetch.declaredAria', { name: row.name })"
                      :disabled="busy || !editable"
                      @input="row.declaredDimension = ($event.target as HTMLInputElement).value; onDeclaredChanged(row)" />
                  </label>
                  <span v-if="row.measuredDimension" class="dimension-tag">
                    {{ $t('modelSettings.service.fetch.dimensionLabel', { value: row.measuredDimension }) }}
                  </span>
                </template>
                <p v-if="row.saveState === 'saved'" class="done-state" role="status">{{ saveStateText(row) }}</p>
                <p v-else-if="row.saveState !== 'idle'" :class="['state-line', row.saveState]" role="status">
                  {{ saveStateText(row) }}
                  <button v-if="row.saveState === 'unknown'" type="button" class="inline-btn" :disabled="busy"
                    @click="emit('refresh')">{{ $t('modelSettings.service.fetch.refreshCheck') }}</button>
                </p>
                <p v-if="!isAddedRow(row) && row.saveState !== 'saved' && row.saveState !== 'saving'"
                  :class="['state-line', preState(row).kind]"
                  role="status">{{ preState(row).text }}</p>
              </div>
            </li>
          </ul>
        </template>
        <p v-else-if="!sessionError" class="empty-state">
          {{ fetching
            ? $t('modelSettings.service.fetch.fetchingHint')
            : !fetchAttempted
              ? (connection.key_configured
                ? $t('modelSettings.service.fetch.pending')
                : $t('modelSettings.service.fetch.needsKey'))
              : $t('modelSettings.service.fetch.noFetched') }}
        </p>
      </section>

      <section v-else class="tab-body manual" id="fetch-models" role="tabpanel" aria-labelledby="fetch-models-tab-manual">
        <p class="hint">{{ $t('modelSettings.service.fetch.manualHint') }}</p>
        <label class="field">
          <span>{{ $t('modelSettings.service.common.remoteId') }}</span>
          <span class="model-input" :class="{ disabled: !editable || busy }">
            <span class="model-mark" aria-hidden="true">
              <BankModelIcon :provider="connection.provider" :model="manual.name.trim()" family :size="18" />
            </span>
            <input v-model="manual.name" type="text" maxlength="100" spellcheck="false" autocomplete="off"
              :placeholder="$t('modelSettings.service.fetch.modelIdPlaceholder')" :disabled="!editable || busy"
              @input="resetTarget(manual)" @change="onManualIdentityChange" />
          </span>
        </label>
        <label class="field">
          <span>{{ $t('modelSettings.service.common.displayNameOptional') }}</span>
          <input v-model="manual.displayName" type="text" maxlength="255"
            :placeholder="$t('modelSettings.service.common.displayNameManualPlaceholder')"
            :disabled="!editable || busy" />
        </label>
        <div class="field-grid">
          <label class="field">
            <span>{{ $t('modelSettings.service.common.purpose') }}</span>
            <span class="purpose-select" :class="{ disabled: !editable || busy }">
              <span v-if="isCheckable(manual.type)" class="purpose-icon" aria-hidden="true">
                <ModelTypeBadge :type="manual.type" icon-only />
              </span>
              <select v-model="manual.type" :disabled="!editable || busy" @change="onManualIdentityChange">
                <option v-for="option in manualPurposes" :key="option.value"
                  :value="option.value">{{ option.label }}</option>
              </select>
            </span>
          </label>
          <label v-if="manual.type === 'Embedding'" class="field">
            <span>{{ $t('modelSettings.service.fetch.declaredDimension') }}</span>
            <input v-model="manual.declaredDimension" type="text" inputmode="numeric"
              :placeholder="$t('modelSettings.service.fetch.declaredPlaceholder')"
              :disabled="!editable || busy" @input="onManualDeclaredInput" />
          </label>
        </div>
        <p v-if="manualDuplicate" class="warning" role="status">{{ $t('modelSettings.service.fetch.manualDuplicate') }}</p>
        <div v-if="manualPrecheckVisible" class="manual-actions">
          <button v-if="isCheckable(manual.type)" type="button" class="secondary-btn" :disabled="!editable || busy"
            @click="probeTarget(manual)">
            {{ manual.type === 'Embedding'
              ? $t('modelSettings.service.fetch.measure')
              : $t('modelSettings.service.common.checks.check') }}
          </button>
          <span v-if="manual.measuredDimension" class="dimension-tag">
            {{ $t('modelSettings.service.fetch.dimensionLabel', { value: manual.measuredDimension }) }}
          </span>
        </div>
        <p v-if="manual.saveState !== 'idle'" :class="['state-line', manual.saveState]" role="status">
          {{ saveStateText(manual) }}
          <button v-if="manual.saveState === 'unknown'" type="button" class="inline-btn" :disabled="busy"
            @click="emit('refresh')">{{ $t('modelSettings.service.fetch.refreshCheck') }}</button>
        </p>
        <p v-if="manualPrecheckVisible" :class="['state-line', preState(manual).kind]"
          role="status">{{ preState(manual).text }}</p>
      </section>
    </div>

    <template #footer-extra>
      <p v-if="mode === 'fetch' && selectedRows.length && !busy" class="hint">
        {{ canSaveSelection
          ? $t('modelSettings.service.fetch.partialHint')
          : $t('modelSettings.service.fetch.selectionIncomplete') }}
      </p>
    </template>
    <template #footer-right>
      <button type="button" class="secondary-btn" :disabled="saving" @click="requestClose">
        {{ saving ? $t('modelSettings.service.common.cancel') : $t('modelSettings.service.common.close') }}
      </button>
      <button v-if="mode === 'fetch'" type="button" class="primary-btn" :disabled="!editable || busy || !canSaveSelection"
        @click="saveSelected">
        {{ saving
          ? $t('modelSettings.service.fetch.saving')
          : $t('modelSettings.service.fetch.saveSelected', { count: saveableSelectedRows.length }) }}
      </button>
      <button v-else type="button" class="primary-btn" :disabled="!editable || busy || !canSaveManual"
        @click="saveManual">
        {{ saving
          ? $t('modelSettings.service.fetch.saving')
          : manual.saveState === 'failed' && manual.canRetry
            ? $t('modelSettings.service.fetch.retryOne')
            : $t('modelSettings.service.fetch.saveOne') }}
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
.key-box { background: var(--kx-bg); border-radius: var(--app-radius-xl); padding: 16px; }
.key-box,
.tab-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--app-space-2);
}
.key-status,
.candidate-head,
.candidate-main,
.candidate-details,
.fetch-tools,
.list-tools,
.manual-actions {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-width: 0;
}
.key-status { margin: 0; color: var(--app-ink); }
.candidate-main {
  max-width: 100%;
  cursor: pointer;
}
.candidate-name {
  min-width: 0;
  color: var(--app-ink);
  font-size: var(--app-text-base);
  font-weight: 500;
  line-height: 20px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.model-mark {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: var(--app-ink-2);
}
.fetch-tools { flex-wrap: wrap; }
.search {
  flex: 1 1 180px;
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  min-height: 36px;
  padding: 0 var(--app-space-2);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-lg);
  background: var(--kx-paper);
  color: var(--app-ink-2);
}

.list-tools { flex-wrap: wrap; color: var(--app-ink-2); }
.list-tools > span { margin-right: auto; }
.field { display: grid; gap: 6px; min-width: 0; color: var(--app-ink-2); }
.field > span { color: var(--app-ink); font-weight: 500; }
.field-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--app-space-3); }
input:not([type=checkbox]),
select,
textarea {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  min-height: 36px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-lg);
  background: var(--kx-paper);
  color: var(--app-ink);
  font: inherit;
}
.search input[type="search"] { border: 0; padding: 0; min-height: 30px; background: transparent; }
.search:focus-within,
.model-input:focus-within {
  border-color: var(--app-focus-border);
  box-shadow: var(--app-field-focus);
}
.search input[type="search"]:focus,
.model-input input:not([type=checkbox]):focus {
  outline: none;
  box-shadow: none;
}
select { cursor: pointer; }
input:disabled,
select:disabled,
button:disabled { opacity: .46; cursor: default; }
input[type=checkbox]:focus-visible,
button:focus-visible { outline: 2px solid var(--app-focus-border); outline-offset: 2px; }
.model-input {
  display: flex;
  align-items: center;
  gap: var(--app-space-2);
  box-sizing: border-box;
  min-width: 0;
  min-height: 36px;
  padding: var(--app-space-1) var(--app-space-2);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-lg);
  background: var(--kx-paper);
  color: var(--app-ink);
}
.model-input input:not([type=checkbox]) {
  flex: 1;
  min-height: 26px;
  padding: 0;
  border: 0;
  background: transparent;
  font-weight: 400;
}
.model-input.disabled { cursor: default; }
.model-input.disabled .model-mark { opacity: .46; }
.purpose-select {
  position: relative;
  display: inline-flex;
  align-items: center;
  flex: none;
  min-width: 0;
}
.purpose-select select {
  width: auto;
  min-width: 128px;
  padding-inline: 34px 28px;
  font-weight: 500;
}
.purpose-icon {
  position: absolute;
  inset-inline-start: 10px;
  top: 50%;
  display: inline-flex;
  align-items: center;
  color: var(--app-ink-2);
  pointer-events: none;
  transform: translateY(-50%);
}
.purpose-select.disabled .purpose-icon { opacity: .46; }
.field .purpose-select,
.field .purpose-select select { width: 100%; }
.primary-btn,
.secondary-btn,
.small-btn,
.inline-btn,
.list-tools button {
  min-height: 32px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-lg);
  background: var(--kx-paper);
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
.error-box {
  padding: var(--app-space-2) var(--app-space-3);
  border-radius: var(--app-radius-lg);
}
.warning {
  background: var(--app-status-pending-bg);
  color: var(--app-status-pending);
}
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
  margin: 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--app-line);
  max-height: min(48vh, 460px);
  scroll-padding-block: var(--app-space-1);
  overflow-y: auto;
}
.candidate {
  display: grid;
  align-content: center;
  gap: 1px;
  box-sizing: border-box;
  min-width: 0;
  min-height: 56px;
  padding: 14px 12px;
}
.candidate + .candidate { border-top: 1px solid var(--app-line); }
.candidate.selected {
  background: var(--app-selected);
}
.candidate.selected .candidate-name { font-weight: 600; }
.candidate.added .candidate-main,
.candidate.ignored .candidate-main { cursor: default; }
.candidate.existing .candidate-name,
.candidate.ignored .candidate-name { color: var(--app-ink-2); }
.candidate.existing .model-mark { opacity: .72; }
.candidate .purpose-select { max-width: min(100%, 168px); }
.candidate .purpose-select select {
  max-width: 100%;
  min-width: 0;
  min-height: 28px;
  height: 28px;
  padding-block: 0;
  padding-inline: 28px 24px;
  overflow: hidden;
  border-color: var(--app-line-strong);
  border-radius: var(--app-radius-sm);
  background: var(--app-sidebar);
  font-size: var(--app-text-xs);
  font-weight: 500;
  line-height: 1.4;
  text-overflow: ellipsis;
}
.candidate .purpose-icon { inset-inline-start: 8px; }
.candidate-action {
  flex: none;
  margin-inline-start: auto;
  background: transparent;
}
.candidate input[type=checkbox] {
  flex: none;
  width: 16px;
  height: 16px;
  margin: 0;
  accent-color: var(--app-ink);
}
.candidate-details {
  flex-wrap: wrap;
  gap: var(--app-space-1) var(--app-space-2);
  min-width: 0;
  padding-inline-start: calc(16px + 20px + var(--app-space-2) + var(--app-space-2));
}
.candidate-details > .state-line,
.candidate-details > .done-state {
  flex: 1 1 auto;
  min-width: 0;
  line-height: 18px;
}
.candidate-note {
  min-width: 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-xs);
  line-height: 18px;
  overflow-wrap: anywhere;
}
.declared {
  display: flex;
  align-items: center;
  flex: 0 1 auto;
  gap: var(--app-space-2);
  min-width: 0;
  color: var(--app-ink-2);
}
.declared span { min-width: 0; overflow-wrap: anywhere; }
.declared input {
  width: 78px;
  min-width: 0;
  min-height: 24px;
  height: 24px;
  padding-inline: var(--app-space-2);
}
.added-purpose {
  display: inline-flex;
  align-items: center;
  justify-content: flex-start;
  flex: none;
  flex-wrap: wrap;
  gap: var(--app-space-1);
  min-width: 0;
  max-width: 100%;
}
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
.added-purpose .badge { padding-block: 0; line-height: 20px; }
.empty-row,
.empty-state { padding: var(--app-space-4); text-align: center; }
.manual { gap: 16px; }
@container (max-width: 520px) {
  .field-grid { grid-template-columns: minmax(0, 1fr); }
  .candidate-head { flex-wrap: wrap; }
  .candidate-name { white-space: normal; overflow-wrap: anywhere; }
  .candidate-details { padding-inline-start: 0; }
}
</style>
