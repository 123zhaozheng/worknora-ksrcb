import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import {
  bankModelService,
  parseInUseConflict,
  type Connection,
  type ConnectionModel,
  type UpdateConnectionInput,
  type ConnectionUpdateResult,
  type CredentialSyncModel,
  type CredentialSyncResultItem,
  type DiscoverResult,
  type InUseConflict,
  type ModelServiceError,
} from '@/api/bankModelService'

export type ModelServiceApi = Pick<typeof bankModelService, 'listConnections' | 'updateConnection' | 'discover'>

export type ModelServiceDraft = {
  display_name: string
  base_url: string
}

type RequestFailure = Partial<ModelServiceError> & {
  status?: number
  $httpStatus?: number
  conflict?: InUseConflict
  message?: string
  error?: unknown
}

function statusOf(reason: unknown): number | undefined {
  if (!reason || typeof reason !== 'object') return undefined
  const failure = reason as RequestFailure
  const status = failure.$httpStatus ?? failure.status
  return typeof status === 'number' && Number.isFinite(status) ? status : undefined
}

function redact(text: string, secret?: string) {
  const key = secret?.trim()
  if (!key) return text
  return text.split(key).join('***').split(secret!).join('***')
}

function errorText(reason: unknown, fallback: string, secret?: string) {
  let text = ''
  if (typeof reason === 'string') {
    text = reason
  } else if (reason && typeof reason === 'object') {
    const failure = reason as RequestFailure
    if (typeof failure.message === 'string') text = failure.message
    else if (typeof failure.error === 'string') text = failure.error
    else if (failure.error && typeof failure.error === 'object') {
      const message = (failure.error as { message?: unknown }).message
      if (typeof message === 'string') text = message
    }
  }
  return redact(text || fallback, secret)
}

function conflictOf(reason: unknown): InUseConflict | null {
  if (reason && typeof reason === 'object') {
    const own = (reason as RequestFailure).conflict
    if (own && own.code === 'embedding_in_use' && Array.isArray(own.libraries)) return own
  }
  if (statusOf(reason) === 409) return parseInUseConflict(reason)
  return null
}

function sanitizeSyncResults(items: CredentialSyncResultItem[], secret?: string) {
  return items.map(item => {
    const next: CredentialSyncResultItem = { ...item }
    if (next.error) next.error = redact(next.error, secret)
    return next
  })
}

/**
 * State for the model-service page (§3.2). Holds connections, selection and
 * non-secret editable fields only. An API key is a function argument that is
 * put into one request body at submit time and never assigned to state.
 */
export function useModelService(api: ModelServiceApi = bankModelService) {
  const connections = ref<Connection[]>([])
  const selectedId = ref('')
  const draft = reactive<ModelServiceDraft>({ display_name: '', base_url: '' })
  const loading = ref(false)
  const saving = ref(false)
  const discovering = ref(false)
  const error = ref('')
  const conflict = ref<InUseConflict | null>(null)
  const credentialTargets = ref<CredentialSyncModel[]>([])
  const syncResults = ref<CredentialSyncResultItem[]>([])
  const discoverResult = ref<DiscoverResult>({ models: [], purposes: {}, truncated: false })

  const selected = computed(() => connections.value.find(item => item.id === selectedId.value))
  const selectedModels = computed<ConnectionModel[]>(() => selected.value?.models ?? [])
  const dirty = computed(() => {
    const current = selected.value
    return !!current && (draft.display_name !== current.display_name || draft.base_url !== current.base_url)
  })
  const canSave = computed(() => !!selected.value?.editable && dirty.value && !saving.value && !loading.value)

  let loadGeneration = 0
  let selectionGeneration = 0
  let listController: AbortController | undefined
  let selectionController: AbortController | undefined

  function resetDiscover() {
    discoverResult.value = { models: [], purposes: {}, truncated: false }
  }

  function clearSelectionTransient() {
    error.value = ''
    conflict.value = null
    credentialTargets.value = []
    syncResults.value = []
    discovering.value = false
    resetDiscover()
  }

  function clearSelection() {
    selectionGeneration++
    selectionController?.abort()
    selectionController = undefined
    selectedId.value = ''
    draft.display_name = ''
    draft.base_url = ''
    saving.value = false
    clearSelectionTransient()
  }

  function reset() {
    loadGeneration++
    selectionGeneration++
    listController?.abort()
    listController = undefined
    selectionController?.abort()
    selectionController = undefined
    connections.value = []
    selectedId.value = ''
    draft.display_name = ''
    draft.base_url = ''
    loading.value = false
    saving.value = false
    clearSelectionTransient()
  }

  onBeforeUnmount(reset)

  function selectConnection(id: string): boolean {
    if (!id) {
      clearSelection()
      return false
    }
    const target = connections.value.find(item => item.id === id)
    if (!target) return false
    if (selectedId.value === id) return true
    selectionGeneration++
    selectionController?.abort()
    selectionController = new AbortController()
    selectedId.value = id
    draft.display_name = target.display_name
    draft.base_url = target.base_url
    saving.value = false
    clearSelectionTransient()
    return true
  }

  async function load(): Promise<Connection[] | null> {
    const turn = ++loadGeneration
    listController?.abort()
    const controller = new AbortController()
    listController = controller
    loading.value = true
    error.value = ''
    try {
      const list = await api.listConnections(controller.signal)
      if (turn !== loadGeneration || controller.signal.aborted) return null
      connections.value = list
      error.value = ''
      const current = selectedId.value ? list.find(item => item.id === selectedId.value) : undefined
      if (current) {
        draft.display_name = current.display_name
        draft.base_url = current.base_url
      } else {
        if (selectedId.value) clearSelection()
        if (list.length) selectConnection(list[0].id)
      }
      return list
    } catch (reason) {
      if (turn === loadGeneration && !controller.signal.aborted) {
        error.value = errorText(reason, '无法加载模型服务，请重新加载。')
      }
      return null
    } finally {
      if (turn === loadGeneration) loading.value = false
      if (listController === controller) listController = undefined
    }
  }

  async function saveConnection(patch: UpdateConnectionInput = {}): Promise<ConnectionUpdateResult | null> {
    const current = selected.value
    if (!current) return null
    const has = (key: keyof UpdateConnectionInput) => Object.prototype.hasOwnProperty.call(patch, key)
    const body: UpdateConnectionInput = {}
    if (has('display_name')) body.display_name = patch.display_name
    else if (draft.display_name !== current.display_name) body.display_name = draft.display_name
    if (has('base_url')) body.base_url = patch.base_url
    else if (draft.base_url !== current.base_url) body.base_url = draft.base_url
    if (has('enabled') && patch.enabled !== undefined) body.enabled = patch.enabled
    const key = typeof patch.api_key === 'string' && patch.api_key.trim() !== '' ? patch.api_key.trim() : ''
    if (key) body.api_key = key
    if (patch.confirm_models !== undefined) body.confirm_models = [...patch.confirm_models]
    if (!Object.keys(body).length) return null

    const id = current.id
    const turn = selectionGeneration
    const controller = selectionController ??= new AbortController()
    saving.value = true
    error.value = ''
    conflict.value = null
    credentialTargets.value = []
    syncResults.value = []
    try {
      const result = await api.updateConnection(id, body, controller.signal)
      if (turn !== selectionGeneration || id !== selectedId.value || controller.signal.aborted) return null
      credentialTargets.value = result.credential_models.map(item => ({ ...item }))
      syncResults.value = sanitizeSyncResults(result.results, key)
      if (result.requires_confirmation) return { ...result, failed: syncResults.value.filter(item => !item.ok) }
      conflict.value = null
      error.value = ''
      if (result.connection) {
        const index = connections.value.findIndex(item => item.id === id)
        if (index >= 0) connections.value.splice(index, 1, result.connection)
        else connections.value.push(result.connection)
        const updated = connections.value.find(item => item.id === id)
        if (updated && selectedId.value === id) {
          draft.display_name = updated.display_name
          draft.base_url = updated.base_url
        }
      }
      return { ...result, failed: syncResults.value.filter(item => !item.ok) }
    } catch (reason) {
      if (turn !== selectionGeneration || id !== selectedId.value || controller.signal.aborted) return null
      const nextConflict = conflictOf(reason)
      if (nextConflict) {
        conflict.value = nextConflict
        error.value = errorText(reason, '该连接仍被向量模型使用，无法修改。', key)
      } else {
        conflict.value = null
        error.value = errorText(reason, '未能保存连接，请稍后重试。', key)
      }
      return null
    } finally {
      if (turn === selectionGeneration) saving.value = false
    }
  }

  async function discover(apiKey = ''): Promise<DiscoverResult | null> {
    const current = selected.value
    if (!current) return null
    const id = current.id
    const turn = selectionGeneration
    const controller = selectionController ??= new AbortController()
    const key = apiKey.trim()
    const input = key ? { api_key: key } : {}
    discovering.value = true
    error.value = ''
    try {
      const result = await api.discover(id, input, controller.signal)
      if (turn !== selectionGeneration || id !== selectedId.value || controller.signal.aborted) return null
      const lower = key.toLowerCase()
      const models = key ? result.models.filter(name => !name.toLowerCase().includes(lower)) : [...result.models]
      const purposes: Record<string, string> = {}
      for (const [name, purpose] of Object.entries(result.purposes)) {
        if (!key || (!name.toLowerCase().includes(lower) && !purpose.toLowerCase().includes(lower))) {
          purposes[name] = purpose
        }
      }
      const safe: DiscoverResult = { models, purposes, truncated: result.truncated }
      discoverResult.value = safe
      return safe
    } catch (reason) {
      if (turn !== selectionGeneration || id !== selectedId.value || controller.signal.aborted) return null
      error.value = errorText(reason, '未能获取模型列表，请稍后重试。', key)
      return null
    } finally {
      if (turn === selectionGeneration) discovering.value = false
    }
  }

  function clearConflict() {
    conflict.value = null
    error.value = ''
  }

  return {
    connections,
    selectedId,
    selected,
    selectedModels,
    draft,
    dirty,
    canSave,
    loading,
    saving,
    discovering,
    error,
    conflict,
    credentialTargets,
    syncResults,
    discoverResult,
    load,
    refresh: load,
    selectConnection,
    saveConnection,
    discover,
    clearConflict,
    reset,
  }
}
