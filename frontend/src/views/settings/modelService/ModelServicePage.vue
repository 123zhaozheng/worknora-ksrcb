<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { DialogPlugin, MessagePlugin } from 'tdesign-vue-next'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import UsageSlotBar from './UsageSlotBar.vue'
import ProviderList from './ProviderList.vue'
import ProviderDetail from './ProviderDetail.vue'
import type { CheckOutcome, KeyCheckOutcome, KeySubmitOutcome, LegacyModel } from './ProviderDetail.vue'
import { useModelService, type ModelServiceApi } from './useModelService'
import {
  bankModelService,
  CONNECTION_MODEL_TYPES,
  ModelServiceError,
  modelServicePaths,
  parseConnection,
  parseConnectionUpdateResult,
  parseInUseConflict,
  type Connection,
  type ConnectionModel,
  type ConnectionUpdateResult,
  type InUseConflict,
  type UpdateConnectionInput,
} from '@/api/bankModelService'
import type { ModelProviderOption } from '@/api/initialization'
import { get, put } from '@/utils/request'
import { useAuthStore } from '@/stores/auth'
import { useModelProvidersStore } from '@/stores/modelProviders'
import { pickLocalized } from '@/stores/modelProvidersState'
import { useAssistantDataChange } from '@/utils/assistantDataChange'

type RawRecord = Record<string, unknown>
type Envelope<T> = { success?: boolean; data?: T; message?: string }
type ServiceModel = ConnectionModel & { top_p?: number }
type ServiceConnection = Omit<Connection, 'models'> & { models: ServiceModel[]; legacyModels: LegacyModel[] }
type AddPreset = { provider?: string; display_name?: string; base_url?: string }

const { locale, t } = useI18n()

const normalizeBase = (value: string) => value.trim().replace(/\/+$/, '')
const isRecord = (value: unknown): value is RawRecord =>
  typeof value === 'object' && value !== null && !Array.isArray(value)
const isSupportedType = (value: unknown): value is ConnectionModel['type'] =>
  typeof value === 'string' && (CONNECTION_MODEL_TYPES as readonly string[]).includes(value)

function redact(text: string, secret = '') {
  const key = secret.trim()
  return key ? text.split(key).join('***') : text
}

function errorMessage(reason: unknown, fallback: string, secret = '') {
  let raw = ''
  if (typeof reason === 'string') raw = reason
  else if (isRecord(reason) && typeof reason.message === 'string') raw = reason.message
  return redact(raw.trim() || fallback, secret)
}

function legacyModel(raw: RawRecord): LegacyModel | null {
  if (typeof raw.id !== 'string' || !raw.id || typeof raw.name !== 'string' || !raw.name) return null
  return {
    id: raw.id,
    name: raw.name,
    ...(typeof raw.display_name === 'string' && raw.display_name ? { display_name: raw.display_name } : {}),
    type: typeof raw.type === 'string' ? raw.type : 'UNKNOWN',
    ...(typeof raw.status === 'string' ? { status: raw.status } : {}),
  }
}

function parseServiceConnection(raw: unknown): ServiceConnection {
  if (!isRecord(raw) || !Array.isArray(raw.models)) {
    return { ...parseConnection(raw), models: [], legacyModels: [] }
  }
  const legacyModels: LegacyModel[] = []
  const models: unknown[] = []
  const topP = new Map<string, number>()
  for (const item of raw.models) {
    if (isRecord(item) && typeof item.type === 'string' && item.type && !isSupportedType(item.type)) {
      const legacy = legacyModel(item)
      if (legacy) legacyModels.push(legacy)
      continue
    }
    models.push(item)
    if (isRecord(item) && typeof item.id === 'string' && typeof item.top_p === 'number' && Number.isFinite(item.top_p)) {
      topP.set(item.id, item.top_p)
    }
  }
  const parsed = parseConnection({ ...raw, models })
  return {
    ...parsed,
    models: parsed.models.map(model => {
      const value = topP.get(model.id)
      return value === undefined ? model : { ...model, top_p: value }
    }),
    legacyModels,
  }
}

async function listConnections(signal?: AbortSignal): Promise<ServiceConnection[]> {
  const reply = await get<Envelope<unknown>>(modelServicePaths.connections, { signal })
  if (reply?.success !== true || !Array.isArray(reply.data)) {
    throw new ModelServiceError(
      reply?.message?.trim() || t('bankAdmin.modelService.common.requestFailed'),
      { status: reply?.$httpStatus },
    )
  }
  return reply.data.map(parseServiceConnection)
}

function normalizeUpdatePayload(payload: unknown) {
  if (!isRecord(payload) || typeof payload.base_url !== 'string' || !Array.isArray(payload.models)) return payload
  if (!payload.models.every(item => isRecord(item) && !isRecord(item.usage))) return payload
  const { models: _models, ...rest } = payload
  return rest
}

async function updateConnection(
  id: string,
  input: UpdateConnectionInput,
  signal?: AbortSignal,
): Promise<ConnectionUpdateResult> {
  const reply = await put<Envelope<unknown>>(modelServicePaths.connection(id), input, { signal })
  if (reply?.success !== true) {
    throw new ModelServiceError(
      reply?.message?.trim() || t('bankAdmin.modelService.common.requestFailed'),
      { status: reply?.$httpStatus },
    )
  }
  return parseConnectionUpdateResult(normalizeUpdatePayload(reply.data))
}

const adapter: ModelServiceApi = {
  listConnections,
  updateConnection,
  discover: (id, input, signal) => bankModelService.discover(id, input, signal),
}

const route = useRoute()
const authStore = useAuthStore()
const providersStore = useModelProvidersStore()
const queryValue = (value: unknown) => typeof value === 'string' ? value.trim() : ''
const initialConnectionQuery = queryValue(route.query.connection)
const initialModelQuery = queryValue(route.query.model_id)
const activeModelId = ref('')
let locationApplied = false

const service = useModelService(adapter)
const {
  connections,
  selected,
  selectedId,
  draft,
  dirty,
  loading,
  saving,
  error,
  conflict,
  credentialTargets,
  syncResults,
} = service

const isAdmin = computed(() => authStore.isSystemAdmin)
const loadedOnce = ref(false)
const loadFailed = ref(false)
const togglingIds = ref<string[]>([])
const deleting = ref(false)
const addOpen = ref(false)
const addSaving = ref(false)
const addError = ref('')
const addForm = reactive({ provider: 'generic', display_name: '', base_url: '' })
const addKeyInput = ref<HTMLInputElement | null>(null)
const addNameInput = ref<HTMLInputElement | null>(null)
const conflictDialog = ref<{ name: string; message: string; conflict: InUseConflict } | null>(null)
let unmounted = false
let refreshGeneration = 0

const genericProvider: ModelProviderOption = {
  value: 'generic',
  label: t('bankAdmin.modelService.common.customProvider'),
  labels: { 'zh-CN': t('bankAdmin.modelService.common.customProvider') },
  description: '',
  defaultUrls: {},
  modelTypes: [],
}

const providerOptions = computed<ModelProviderOption[]>(() => {
  const list = providersStore.providersFor('')
  return list.some(item => item.value === 'generic') ? list : [genericProvider, ...list]
})
const initialLoading = computed(() => !loadedOnce.value ||
  (loading.value && !connections.value.length && !loadFailed.value))

function displayProviderLabel(id: string) {
  if (id === 'generic') return t('bankAdmin.modelService.common.customProvider')
  return providersStore.labelFor(id, String(locale.value || '')) || id
}

function optionLabel(option: ModelProviderOption) {
  return option.value === 'generic'
    ? t('bankAdmin.modelService.common.customProvider')
    : pickLocalized(option.labels, String(locale.value || ''), option.label || option.value)
}

function defaultUrlFor(id: string) {
  const urls = providersStore.providerById(id)?.defaultUrls || {}
  return urls.chat || urls.embedding || urls.rerank || urls.vllm || Object.values(urls).find(Boolean) || ''
}

const addBasePreview = computed(() => {
  const base = normalizeBase(addForm.base_url)
  return base ? `${base}/models` : ''
})

function connectionContainsModel(connection: Connection, modelId: string) {
  return connection.models.some(model => model.id === modelId) ||
    (connection as ServiceConnection).legacyModels?.some(model => model.id === modelId) === true
}

function applyInitialLocation() {
  if (locationApplied) return
  locationApplied = true
  const list = service.connections.value
  let targetConnectionId = ''
  let targetModelId = ''
  if (initialModelQuery) {
    const matched = list.find(connection => connectionContainsModel(connection, initialModelQuery))
    if (matched) {
      targetConnectionId = matched.id
      if (matched.models.some(model => model.id === initialModelQuery)) targetModelId = initialModelQuery
      else MessagePlugin.warning(t('bankAdmin.modelService.page.legacyModel'))
    } else {
      MessagePlugin.warning(t('bankAdmin.modelService.page.modelMissing'))
    }
  }
  if (!targetConnectionId && initialConnectionQuery) {
    if (list.some(connection => connection.id === initialConnectionQuery)) targetConnectionId = initialConnectionQuery
    else MessagePlugin.warning(t('bankAdmin.modelService.page.connectionMissing'))
  }
  if (!targetConnectionId) return
  service.selectConnection(targetConnectionId)
  activeModelId.value = targetModelId
}

async function reloadConnections(options: { preserveDraft?: boolean } = {}) {
  if (!authStore.isSystemAdmin) return null
  const turn = ++refreshGeneration
  const connectionId = service.selectedId.value
  const snapshot = options.preserveDraft && service.dirty.value
    ? { display_name: service.draft.display_name, base_url: service.draft.base_url }
    : null
  if (!service.connections.value.length) loadFailed.value = false
  const list = await service.load()
  if (unmounted || turn !== refreshGeneration) return null
  loadedOnce.value = true
  if (!list) {
    if (service.error.value) loadFailed.value = true
    return null
  }
  loadFailed.value = false
  if (snapshot && service.selectedId.value === connectionId) {
    service.draft.display_name = snapshot.display_name
    service.draft.base_url = snapshot.base_url
  }
  if (activeModelId.value) {
    const current = service.selected.value
    if (!current || !current.models.some(model => model.id === activeModelId.value)) activeModelId.value = ''
  }
  return list
}

async function retryLoad() {
  const list = await reloadConnections({ preserveDraft: connections.value.length > 0 })
  if (list) applyInitialLocation()
}

const slotsBar = ref<InstanceType<typeof UsageSlotBar>>()
const detail = ref<InstanceType<typeof ProviderDetail>>()
const defaultsDirty = computed(() => !!slotsBar.value?.dirty)
const detailDirty = computed(() => dirty.value || !!detail.value?.keyEditing)
const hasDraft = computed(() => defaultsDirty.value || detailDirty.value)
const isSaving = computed(() => saving.value || !!slotsBar.value?.saving || !!detail.value?.keyBusy || addSaving.value)

let pendingLeave: Promise<boolean> | undefined
function confirmLeave() {
  if (isSaving.value) return false
  if (!hasDraft.value) return true
  if (pendingLeave) return pendingLeave
  pendingLeave = new Promise<boolean>(resolve => {
    const dialog = DialogPlugin.confirm({
      header: t('common.unsavedChanges.title'),
      body: t('common.unsavedChanges.body'),
      theme: 'warning',
      confirmBtn: { content: t('common.unsavedChanges.discard'), theme: 'danger' },
      cancelBtn: t('common.unsavedChanges.keepEditing'),
      onConfirm: () => finish(true),
      onClose: () => finish(false),
    })
    function finish(leave: boolean) {
      pendingLeave = undefined
      resolve(leave && !isSaving.value)
      dialog.destroy()
    }
  })
  return pendingLeave
}

function reset() {
  slotsBar.value?.reset()
  detail.value?.cancelKeyEditor()
  resetDraft()
}
defineExpose({ dirty: hasDraft, saving: isSaving, reset, confirmLeave })

async function selectConnection(id: string) {
  // Defaults belong to the whole bank. Only the detail draft would be lost
  // on provider change; the default selection must survive this operation.
  if (id === selectedId.value || isSaving.value) return
  if (detailDirty.value && !await confirmLeave()) return
  if (unmounted || isSaving.value || !service.selectConnection(id)) return
  activeModelId.value = ''
}

function openAddDialog(preset?: AddPreset) {
  if (!authStore.isSystemAdmin || isSaving.value || detailDirty.value) return
  const provider = preset?.provider || 'generic'
  addForm.provider = provider
  addForm.display_name = preset?.display_name ?? (provider === 'generic' ? '' : displayProviderLabel(provider))
  addForm.base_url = preset?.base_url ?? defaultUrlFor(provider)
  addError.value = ''
  if (addKeyInput.value) addKeyInput.value.value = ''
  addOpen.value = true
  void nextTick(() => addNameInput.value?.focus())
}

function setAddOpen(visible: boolean) {
  if (!visible && addSaving.value) return
  if (!visible && addKeyInput.value) addKeyInput.value.value = ''
  addOpen.value = visible
}

function resetAddForm() {
  if (addKeyInput.value) addKeyInput.value.value = ''
  addError.value = ''
  addForm.provider = 'generic'
  addForm.display_name = ''
  addForm.base_url = ''
}

function changeAddProvider(event: Event) {
  const next = (event.target as HTMLSelectElement).value
  const previous = addForm.provider
  const previousUrl = normalizeBase(defaultUrlFor(previous))
  const previousLabel = displayProviderLabel(previous)
  addForm.provider = next
  if (!addForm.base_url.trim() || normalizeBase(addForm.base_url) === previousUrl) addForm.base_url = defaultUrlFor(next)
  if (!addForm.display_name.trim() || addForm.display_name.trim() === previousLabel) {
    addForm.display_name = next === 'generic' ? '' : displayProviderLabel(next)
  }
  addError.value = ''
}

async function createConnection() {
  if (addSaving.value || !authStore.isSystemAdmin) return
  const input = addKeyInput.value
  const apiKey = input?.value.trim() ?? ''
  if (input) input.value = ''
  const display_name = addForm.display_name.trim()
  const base_url = normalizeBase(addForm.base_url)
  if (!display_name || Array.from(display_name).length > 100) {
    addError.value = t('bankAdmin.modelService.page.nameRequired')
    return
  }
  if (!base_url) {
    addError.value = t('bankAdmin.modelService.common.baseRequired')
    return
  }
  addSaving.value = true
  addError.value = ''
  try {
    const created = await bankModelService.createConnection({
      scope: 'workspace',
      provider: addForm.provider.trim() || 'generic',
      display_name,
      base_url,
      ...(apiKey ? { api_key: apiKey } : {}),
    })
    if (unmounted) return
    addOpen.value = false
    resetAddForm()
    await reloadConnections({ preserveDraft: true })
    if (service.connections.value.some(item => item.id === created.id)) {
      service.selectConnection(created.id)
      activeModelId.value = ''
    }
    MessagePlugin.success(t('bankAdmin.modelService.page.added'))
  } catch (reason) {
    if (!unmounted) addError.value = errorMessage(reason, t('bankAdmin.modelService.page.addFailed'), apiKey)
  } finally {
    if (input) input.value = ''
    if (!unmounted) addSaving.value = false
  }
}

async function saveSelectedDetails() {
  const current = service.selected.value
  if (!current || !authStore.isSystemAdmin || !current.editable || service.saving.value) return
  const display_name = service.draft.display_name.trim()
  const base_url = normalizeBase(service.draft.base_url)
  if (!display_name || !base_url) return
  const baseChanged = base_url !== normalizeBase(current.base_url)
  const vectorLocked = current.models.some(model => model.type === 'Embedding' &&
    (model.locked_fields.includes('base_url') || model.usage.libraries > 0))
  if (baseChanged && (vectorLocked || current.key_configured)) return
  const patch: UpdateConnectionInput = {}
  if (display_name !== current.display_name) patch.display_name = display_name
  if (baseChanged) patch.base_url = base_url
  if (!Object.keys(patch).length) {
    resetDraft()
    return
  }
  const result = await service.saveConnection(patch)
  if (!result || result.requires_confirmation || unmounted) return
  await reloadConnections({ preserveDraft: false })
  MessagePlugin.success(t('bankAdmin.modelService.page.savedDetails'))
}

function resetDraft() {
  const current = service.selected.value
  if (!current) return
  service.draft.display_name = current.display_name
  service.draft.base_url = current.base_url
}

function showConflict(name: string, message: string, conflict: InUseConflict) {
  conflictDialog.value = { name, message, conflict }
}

async function changeEnabled(connection: Connection, enabled: boolean) {
  if (!authStore.isSystemAdmin || !connection.editable || service.loading.value) return false
  if (togglingIds.value.includes(connection.id)) return false
  const id = connection.id
  togglingIds.value = [...togglingIds.value, id]
  try {
    const result = await updateConnection(id, { enabled })
    if (result.requires_confirmation || unmounted) return false
    await reloadConnections({ preserveDraft: true })
    if (!unmounted) {
      MessagePlugin.success(enabled
        ? t('bankAdmin.modelService.page.enabledToast')
        : t('bankAdmin.modelService.page.disabledToast'))
    }
    return true
  } catch (reason) {
    if (!unmounted) {
      const reasonConflict = parseInUseConflict(reason)
      const message = errorMessage(reason, t('bankAdmin.modelService.page.toggleFailed'))
      if (reasonConflict) showConflict(connection.display_name, message, reasonConflict)
      else MessagePlugin.error(message)
    }
    return false
  } finally {
    if (!unmounted) togglingIds.value = togglingIds.value.filter(value => value !== id)
  }
}

function onListToggle(connection: Connection, enabled: boolean) {
  void changeEnabled(connection, enabled)
}

function onDetailToggle(enabled: boolean) {
  const current = service.selected.value
  if (current) void changeEnabled(current, enabled)
}

async function runModelChecks(ids: string[], signal: AbortSignal) {
  const outcomes: Record<string, KeyCheckOutcome> = {}
  await Promise.all(ids.map(async id => {
    if (signal.aborted) {
      outcomes[id] = { state: 'skipped' }
      return
    }
    try {
      const check = await bankModelService.checkModel(id, signal)
      outcomes[id] = { state: check.ok ? 'passed' : 'failed', latency_ms: check.latency_ms }
    } catch {
      outcomes[id] = signal.aborted
        ? { state: 'skipped' }
        : { state: 'error', error: t('bankAdmin.modelService.common.checkRequestFailed') }
    }
  }))
  return outcomes
}

async function submitConnectionKey(
  apiKey: string,
  confirmModels: string[],
  signal: AbortSignal,
): Promise<KeySubmitOutcome> {
  const current = service.selected.value
  if (!current || !authStore.isSystemAdmin || !current.editable) return { status: 'stale', results: [], checks: {} }
  if (service.dirty.value) {
    return { status: 'failed', results: [], checks: {}, message: t('bankAdmin.modelService.common.saveDraftFirst') }
  }
  const key = apiKey.trim()
  if (!key) return { status: 'failed', results: [], checks: {}, message: t('bankAdmin.modelService.page.keyRequired') }
  const connectionId = current.id
  const patch: UpdateConnectionInput = { api_key: key }
  const targets = Array.from(new Set(confirmModels.filter(Boolean)))
  if (targets.length) patch.confirm_models = targets
  const result = await service.saveConnection(patch)
  if (!result) {
    if (signal.aborted || service.selectedId.value !== connectionId || unmounted) {
      return { status: 'stale', results: [], checks: {} }
    }
    const message = service.error.value || t('bankAdmin.modelService.page.keyFailed')
    await reloadConnections({ preserveDraft: true })
    return { status: 'failed', results: [], checks: {}, message }
  }
  if (result.requires_confirmation) {
    return {
      status: 'confirmation',
      results: [],
      checks: {},
      targets: service.credentialTargets.value.map(item => ({ ...item })),
    }
  }
  const results = service.syncResults.value.map(item => ({ ...item }))
  const modelIds = new Set(current.models.map(model => model.id))
  const checkIds = results.filter(item => item.ok && modelIds.has(item.model_id)).map(item => item.model_id)
  const checks = checkIds.length ? await runModelChecks(checkIds, signal) : {}
  if (signal.aborted || service.selectedId.value !== connectionId || unmounted) {
    return { status: 'stale', results, checks }
  }
  await reloadConnections({ preserveDraft: true })
  return { status: 'done', results, checks }
}

async function retryConnectionChecks(ids: string[], signal: AbortSignal) {
  const current = service.selected.value
  if (!current) return {}
  const connectionId = current.id
  const modelIds = new Set(current.models.map(model => model.id))
  const targetIds = ids.filter(id => modelIds.has(id))
  if (!targetIds.length) return {}
  const outcomes = await runModelChecks(targetIds, signal)
  if (!signal.aborted && service.selectedId.value === connectionId && !unmounted) {
    await reloadConnections({ preserveDraft: true })
  }
  return outcomes
}

async function checkSelectedConnection(signal: AbortSignal): Promise<CheckOutcome> {
  const current = service.selected.value
  if (!current) return { ok: false, message: t('bankAdmin.modelService.page.checkNeedTarget') }
  const connectionId = current.id
  const probeModel = current.models.find(model => model.status === 'active')
  const canDiscover = current.editable && current.key_configured && !!current.base_url.trim()
  if (!probeModel && !canDiscover) {
    return { ok: false, message: t('bankAdmin.modelService.page.checkNeedTarget') }
  }
  try {
    let ok = true
    let message = ''
    if (probeModel) {
      const check = await bankModelService.checkModel(probeModel.id, signal)
      ok = check.ok
      message = ok
        ? t('bankAdmin.modelService.page.checkPassed', { ms: check.latency_ms })
        : t('bankAdmin.modelService.page.checkFailed')
    } else {
      const discovered = await bankModelService.discover(connectionId, {}, signal)
      message = t('bankAdmin.modelService.page.discoverPassed', { count: discovered.models.length })
    }
    if (signal.aborted || service.selectedId.value !== connectionId || unmounted) {
      return { ok: false, message: '' }
    }
    await reloadConnections({ preserveDraft: true })
    return { ok, message }
  } catch (reason) {
    if (signal.aborted || service.selectedId.value !== connectionId || unmounted) {
      return { ok: false, message: '' }
    }
    return { ok: false, message: errorMessage(reason, t('bankAdmin.modelService.common.checkRequestFailed')) }
  }
}

async function deleteSelectedConnection() {
  const current = service.selected.value
  if (!current || deleting.value || !authStore.isSystemAdmin || !current.editable || current.scope !== 'workspace') return
  if ((current as ServiceConnection).legacyModels?.length) return
  const occupied = current.models.some(model =>
    model.usage.libraries > 0 ||
    model.usage.default_for.length > 0 ||
    model.locked_fields.length > 0)
  if (occupied) return
  deleting.value = true
  try {
    await bankModelService.deleteConnection(current.id)
    if (unmounted) return
    MessagePlugin.success(t('bankAdmin.modelService.page.deleted'))
    activeModelId.value = ''
    const remaining = service.connections.value.filter(item => item.id !== current.id)
    service.connections.value = remaining
    service.selectConnection(remaining[0]?.id ?? '')
    await reloadConnections({ preserveDraft: false })
  } catch (reason) {
    if (unmounted) return
    const reasonConflict = parseInUseConflict(reason)
    const message = errorMessage(reason, t('bankAdmin.modelService.page.deleteFailed'))
    if (reasonConflict) showConflict(current.display_name, message, reasonConflict)
    else MessagePlugin.error(message)
  } finally {
    if (!unmounted) deleting.value = false
  }
}

async function refreshFromDetail(connectionId: string) {
  if (connectionId !== service.selectedId.value) return
  await reloadConnections({ preserveDraft: true })
}

function handleUsageRefresh() {
  void reloadConnections({ preserveDraft: true })
}

watch(
  () => [authStore.currentUserId, authStore.effectiveTenantId, authStore.isSystemAdmin],
  () => {
    activeModelId.value = ''
    togglingIds.value = []
    conflictDialog.value = null
    addOpen.value = false
    service.reset()
    if (!authStore.isSystemAdmin) {
      loadedOnce.value = true
      loadFailed.value = false
      return
    }
    loadedOnce.value = false
    loadFailed.value = false
    void reloadConnections().then(list => {
      if (list && !unmounted) applyInitialLocation()
    })
  },
)

onMounted(async () => {
  if (!authStore.isSystemAdmin) {
    loadedOnce.value = true
    return
  }
  void providersStore.ensureLoaded('').catch(() => {})
  const list = await reloadConnections()
  if (list && !unmounted) applyInitialLocation()
})

onBeforeUnmount(() => {
  unmounted = true
  refreshGeneration++
  if (addKeyInput.value) addKeyInput.value.value = ''
})

useAssistantDataChange(() => {
  if (authStore.isSystemAdmin && !addOpen.value) void reloadConnections({ preserveDraft: true })
}, { areas: ['model'] })
</script>

<template>
  <section class="model-service" aria-labelledby="model-service-title">
    <header class="model-service__header">
      <div>
        <h2 id="model-service-title">{{ $t('bankAdmin.modelService.page.title') }}</h2>
        <p>{{ $t('bankAdmin.modelService.page.subtitle') }}</p>
      </div>
      <t-button v-if="isAdmin && connections.length" id="model-discovery-open" data-guide="settings-add-model"
        theme="default" variant="outline"
        :disabled="initialLoading || loading || isSaving || detailDirty" @click="openAddDialog()">
        <template #icon><KxzIcon name="add" /></template>{{ $t('bankAdmin.modelService.page.addProvider') }}
      </t-button>
    </header>

    <div v-if="!isAdmin" class="model-service__empty" role="alert">
      {{ $t('bankAdmin.modelService.page.adminOnly') }}
    </div>
    <template v-else>
      <div class="model-service__usage">
        <UsageSlotBar ref="slotsBar" :connections="connections" @refresh="handleUsageRefresh" />
      </div>

      <div v-if="initialLoading" class="model-service__loading" role="status"
        :aria-label="$t('bankAdmin.modelService.page.loadingLabel')">
        <span class="app-skeleton" />
        <div class="model-service__loading-grid">
          <span class="app-skeleton" />
          <span class="app-skeleton" />
        </div>
      </div>

      <div v-else-if="loadFailed && !connections.length" class="model-service__empty" role="alert">
        <span>{{ error || $t('bankAdmin.modelService.page.loadFailed') }}</span>
        <t-button theme="default" variant="outline" size="small" @click="retryLoad">
          {{ $t('bankAdmin.modelService.common.reload') }}
        </t-button>
      </div>

      <template v-else>
        <div v-if="loadFailed && connections.length" class="model-service__alert" role="alert">
          <span>{{ error || $t('bankAdmin.modelService.page.loadFailed') }}</span>
          <t-button size="small" variant="outline" theme="default" @click="retryLoad">
            {{ $t('bankAdmin.modelService.common.reload') }}
          </t-button>
        </div>
        <div class="model-service__grid" :class="{ 'model-service__grid--first': !connections.length }" data-guide="settings-models">
          <ProviderList :connections="connections" :providers="providerOptions" :selected-id="selectedId"
            :disabled="loading || isSaving || detailDirty || togglingIds.length > 0" :toggling-ids="togglingIds"
            @select="selectConnection" @toggle="onListToggle" @add="openAddDialog()"
            @add-provider="provider => openAddDialog({ provider })" />
          <div class="model-service__detail">
            <ProviderDetail v-if="selected" ref="detail" :key="selected.id" :connection="selected"
              :defaults-dirty="defaultsDirty"
              :model-id="activeModelId || undefined" :draft="draft" :dirty="dirty"
              :saving="saving || togglingIds.includes(selectedId)" :loading="loading" :deleting="deleting"
              :error="error" :conflict="conflict" :credential-targets="credentialTargets"
              :sync-results="syncResults" :submit-key="submitConnectionKey"
              :retry-checks="retryConnectionChecks" :check-connection="checkSelectedConnection"
              @save="saveSelectedDetails" @reset="resetDraft" @toggle="onDetailToggle"
              @delete="deleteSelectedConnection" @refresh="refreshFromDetail"
              @new-connection="openAddDialog" />
            <div v-else-if="connections.length" class="model-service__empty">
              {{ $t('bankAdmin.modelService.page.selectHint') }}
            </div>
            <div v-else class="model-service__first">
              <span class="first-icon"><KxzIcon name="server" size="26px" aria-hidden="true" /></span>
              <h3>{{ $t('bankAdmin.modelService.providerList.empty') }}</h3>
              <p>{{ $t('bankAdmin.modelService.providerList.emptyHint') }}</p>
              <t-button id="model-discovery-open" data-guide="settings-add-model" theme="primary"
                :disabled="loading || isSaving" @click="openAddDialog()">
                <template #icon><KxzIcon name="add" /></template>{{ $t('bankAdmin.modelService.page.addProvider') }}
              </t-button>
            </div>
          </div>
        </div>
      </template>
    </template>

    <t-dialog attach="body" placement="center" :z-index="2300" :visible="addOpen"
      :header="$t('bankAdmin.modelService.page.addProvider')"
      :footer="false" width="min(520px, calc(100vw - 32px))" :close-on-overlay-click="!addSaving"
      :close-on-esc-keydown="!addSaving" @update:visible="setAddOpen" @closed="resetAddForm">
      <form class="add-form" @submit.prevent="createConnection">
        <label class="field">
          <span>{{ $t('bankAdmin.modelService.page.addProviderLabel') }}</span>
          <select :value="addForm.provider" :disabled="addSaving" @change="changeAddProvider">
            <option v-for="option in providerOptions" :key="option.value" :value="option.value">{{ optionLabel(option) }}</option>
          </select>
          <small>{{ $t('bankAdmin.modelService.page.addProviderHint') }}</small>
        </label>
        <label class="field">
          <span>{{ $t('bankAdmin.modelService.page.addName') }}</span>
          <input ref="addNameInput" v-model="addForm.display_name" type="text" maxlength="100" autocomplete="off"
            :placeholder="$t('bankAdmin.modelService.common.namePlaceholder')" :disabled="addSaving" />
        </label>
        <label class="field">
          <span>{{ $t('bankAdmin.modelService.common.apiBaseUrl') }}</span>
          <input v-model="addForm.base_url" type="url" inputmode="url" spellcheck="false" autocomplete="off"
            :placeholder="$t('bankAdmin.modelService.common.baseUrlPlaceholder')" :disabled="addSaving" />
          <small v-if="addBasePreview">{{ $t('bankAdmin.modelService.common.willRequest', { url: addBasePreview }) }}</small>
        </label>
        <label class="field">
          <span>{{ $t('bankAdmin.modelService.page.addKey') }}</span>
          <input ref="addKeyInput" type="password" autocomplete="new-password" spellcheck="false" autocapitalize="off"
            :placeholder="$t('bankAdmin.modelService.page.addKeyPlaceholder')" :disabled="addSaving" />
          <small>{{ $t('bankAdmin.modelService.common.keyPersistenceHint') }}</small>
        </label>
        <p v-if="addError" class="notice notice--error" role="alert">{{ addError }}</p>
        <div class="dialog-actions">
          <t-button theme="default" variant="text" :disabled="addSaving" @click="setAddOpen(false)">
            {{ $t('bankAdmin.modelService.common.cancel') }}
          </t-button>
          <t-button theme="primary" type="submit" :loading="addSaving">
            {{ $t('bankAdmin.modelService.page.create') }}
          </t-button>
        </div>
      </form>
    </t-dialog>

    <t-dialog attach="body" placement="center" :z-index="2300" :visible="!!conflictDialog"
      :header="conflictDialog
        ? $t('bankAdmin.modelService.page.conflictTitle', { name: conflictDialog.name })
        : ''" :footer="false"
      width="min(520px, calc(100vw - 32px))" @update:visible="(visible: boolean) => { if (!visible) conflictDialog = null }">
      <div v-if="conflictDialog" class="conflict-dialog">
        <p>{{ conflictDialog.message || $t('bankAdmin.modelService.page.conflictMessage') }}</p>
        <ul v-if="conflictDialog.conflict.libraries.length" class="conflict-list">
          <li v-for="library in conflictDialog.conflict.libraries.slice(0, 12)" :key="library.id">
            <strong>{{ library.name || library.id }}</strong>
            <span>{{ $t('bankAdmin.modelService.common.documentsCount', { count: library.documents }) }}</span>
          </li>
        </ul>
        <p v-if="conflictDialog.conflict.total > Math.min(12, conflictDialog.conflict.libraries.length)" class="muted">
          {{ $t('bankAdmin.modelService.page.conflictMore', {
            total: conflictDialog.conflict.total,
            shown: Math.min(12, conflictDialog.conflict.libraries.length),
          }) }}
        </p>
        <div class="dialog-actions">
          <t-button theme="default" variant="outline" @click="conflictDialog = null">
            {{ $t('bankAdmin.modelService.common.close') }}
          </t-button>
        </div>
      </div>
    </t-dialog>
  </section>
</template>

<style scoped>
.model-service {
  width: 100%;
  min-width: 0;
  container-type: inline-size;
  padding-bottom: var(--app-space-4);
  color: var(--app-ink);
}

.model-service__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--app-space-4);
  margin-bottom: var(--app-space-4);
}

.model-service__header h2 {
  margin: 0;
  font-size: var(--app-page-title);
  font-weight: 600;
  line-height: 1.3;
}

.model-service__header p {
  margin: var(--app-space-1) 0 0;
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.6;
}

.model-service__usage,
.model-service__detail,
.model-service__alert {
  min-width: 0;
}

.model-service__usage {
  margin-bottom: var(--app-space-5);
}

.model-service__grid {
  display: grid;
  grid-template-columns: minmax(208px, 26%) minmax(0, 1fr);
  gap: var(--app-space-4);
  align-items: start;
  min-width: 0;
}

.model-service__grid > * {
  min-width: 0;
}

.model-service__empty {
  display: grid;
  justify-items: center;
  gap: var(--app-space-3);
  padding: var(--app-space-8) var(--app-space-4);
  border: 1px dashed var(--app-line-strong);
  border-radius: var(--app-radius-lg);
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  text-align: center;
}

.model-service__alert {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--app-space-3);
  margin-bottom: var(--app-space-3);
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  color: var(--app-status-danger);
  font-size: var(--app-text-sm);
}

.model-service__loading {
  display: grid;
  gap: var(--app-space-3);
}

.model-service__loading > span {
  min-height: 64px;
}

.model-service__loading-grid {
  display: grid;
  grid-template-columns: minmax(208px, 26%) minmax(0, 1fr);
  gap: var(--app-space-4);
}

.model-service__loading-grid span {
  min-height: 180px;
}

.add-form { padding: var(--app-space-1); }

.add-form,
.conflict-dialog {
  display: grid;
  gap: var(--app-space-3);
  color: var(--app-ink);
  font-size: var(--app-text-base);
}

.field {
  display: grid;
  gap: 6px;
  min-width: 0;
}

.field > span {
  font-size: var(--app-text-base);
  font-weight: 500;
}

.field small,
.muted {
  color: var(--app-ink-2);
  font-size: var(--app-text-sm);
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.field input,
.field select {
  box-sizing: border-box;
  width: 100%;
  min-height: 32px;
  padding: 0 var(--app-space-3);
  border: 1px solid var(--app-line-strong);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  color: var(--app-ink);
  font: inherit;
}

.field input:focus-visible,
.field select:focus-visible {
  outline: 2px solid var(--app-focus-border);
  outline-offset: 2px;
}

.notice {
  margin: 0;
  padding: var(--app-space-2) var(--app-space-3);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  background: var(--app-surface);
  font-size: var(--app-text-sm);
  line-height: 1.6;
}

.notice--error {
  border-color: var(--app-line-strong);
  color: var(--app-status-danger);
}

.model-service__alert,
.notice--error {
  border-color: var(--app-line);
}

.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--app-space-2);
  margin-top: var(--app-space-1);
}

.conflict-dialog p {
  margin: 0;
  line-height: 1.6;
}

.conflict-list {
  margin: 0;
  padding: 0;
  list-style: none;
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-md);
  overflow: hidden;
}

.conflict-list li {
  display: flex;
  justify-content: space-between;
  gap: var(--app-space-3);
  padding: var(--app-space-2) var(--app-space-3);
  font-size: var(--app-text-sm);
}

.conflict-list li + li {
  border-top: 1px solid var(--app-line);
}

.conflict-list span {
  color: var(--app-ink-2);
}

@container (max-width: 640px) {
  .model-service__header {
    flex-wrap: wrap;
  }

  .model-service__grid,
  .model-service__loading-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 720px) {
  .model-service__header .t-button,
  .dialog-actions .t-button {
    min-height: 44px;
  }

  .field input,
  .field select {
    min-height: 44px;
  }
}

.model-service__header { align-items: center; }
.model-service__header p { max-width: 56ch; }
.model-service__first {
  display: grid;
  justify-items: center;
  align-content: center;
  gap: var(--app-space-2);
  min-height: 240px;
  height: 100%;
  padding: var(--app-space-6);
  border: 1px solid var(--app-line);
  border-radius: var(--app-radius-lg);
  background: var(--app-surface);
  box-sizing: border-box;
  text-align: center;
}
.model-service__first .first-icon {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  margin-bottom: var(--app-space-2);
  background: var(--app-sidebar);
  border-radius: var(--app-radius-xl);
}
.model-service__first h3 {
  font-size: var(--app-text-lg);
  font-weight: 600;
  margin: 0;
}
.model-service__first p {
  font-size: var(--app-text-base);
  color: var(--app-ink-2);
  margin: 0 0 var(--app-space-2);
}
@media (min-width: 1060px) and (min-height: 690px) {
  .model-service {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    padding-bottom: 0;
  }
  .model-service__header { min-height: 52px; margin-bottom: var(--app-space-2); }
  .model-service__grid {
    flex: 1;
    min-height: 240px;
    grid-template-rows: minmax(0, 1fr);
    align-items: stretch;
  }
  .model-service__detail { min-height: 0; }
}
@container (max-width: 640px) {
  .model-service__grid--first .model-service__detail { order: -1; }
}
@media (max-width: 720px) {
  .model-service__first .t-button { min-height: 44px; }
}
</style>
