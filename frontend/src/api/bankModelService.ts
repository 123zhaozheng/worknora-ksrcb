// Typed client for docs/bank/model-service-redesign-plan.md §4.2 / §7.3.
// Secrets are request-only values: no response parser keeps api_key/app_secret,
// and only whitelisted contract fields are projected into Connection objects.
import { del, get, patch, post, put } from '@/utils/request'

const ADMIN = '/api/v1/bank/space/admin'
const enc = encodeURIComponent

export const modelServicePaths = {
  connections: `${ADMIN}/model-connections`,
  connection: (id: string) => `${ADMIN}/model-connections/${enc(id)}`,
  discover: (id: string) => `${ADMIN}/model-connections/${enc(id)}/discover`,
  candidateCheck: (id: string) => `${ADMIN}/model-connections/${enc(id)}/candidate-check`,
  models: (id: string) => `${ADMIN}/model-connections/${enc(id)}/models`,
  model: (id: string) => `${ADMIN}/models/${enc(id)}`,
  modelUsage: (id: string) => `${ADMIN}/models/${enc(id)}/usage`,
  modelCheck: `${ADMIN}/model-check`,
  policy: `${ADMIN}/model-policy`,
} as const

export const CONNECTION_MODEL_TYPES = ['KnowledgeQA', 'Embedding', 'Rerank', 'VLLM'] as const
export const USAGE_SLOTS = ['text', 'embedding', 'rerank'] as const

export type ConnectionScope = 'bank'
export type ConnectionModelType = typeof CONNECTION_MODEL_TYPES[number]
export type UsageSlot = typeof USAGE_SLOTS[number]

export type ModelCheck = { ok: boolean; at: string; latency_ms: number }

export type ConnectionModelUsage = {
  libraries: number
  default_for: UsageSlot[]
}

export type ConnectionModel = {
  id: string
  name: string
  display_name: string
  type: ConnectionModelType
  dimension?: number
  context_window?: number
  max_output_tokens?: number
  temperature?: number
  status: string
  check?: ModelCheck
  usage: ConnectionModelUsage
  locked_fields: string[]
  deletable?: boolean
}

export type Connection = {
  id: string
  scope: ConnectionScope
  provider: string
  display_name: string
  base_url: string
  models_url: string
  enabled: boolean
  key_configured: boolean
  key_set_at?: string
  last_fetch_at?: string
  editable: boolean
  deletable?: boolean
  models: ConnectionModel[]
}

export type InUseConflict = {
  code: 'embedding_in_use'
  libraries: { id: string; name: string; documents: number }[]
  total: number
}

export type CreateConnectionInput = {
  scope?: ConnectionScope
  provider?: string
  display_name: string
  base_url: string
  api_key?: string
  enabled?: boolean
}

export type UpdateConnectionInput = {
  display_name?: string
  base_url?: string
  enabled?: boolean
  /** One-shot credential; never persisted client-side. */
  api_key?: string
  /** Must match the model ids returned by the preflight response. */
  confirm_models?: string[]
}

export type CredentialSyncModel = {
  id: string
  name: string
  display_name?: string
}

export type CredentialSyncResultItem = {
  model_id: string
  name?: string
  ok: boolean
  error?: string
}

export type ConnectionUpdateResult = {
  connection?: Connection
  requires_confirmation: boolean
  credential_models: CredentialSyncModel[]
  results: CredentialSyncResultItem[]
  failed: CredentialSyncResultItem[]
}

export type DiscoverResult = {
  models: string[]
  purposes: Record<string, string>
  truncated: boolean
}

export type CandidateCheckInput = {
  provider?: string
  name: string
  type: ConnectionModelType
  base_url?: string
  models_url?: string
  target_url?: string
  api_key?: string
}

export type CandidateCheckResult = {
  ok: boolean
  dimension?: number
  reason?: string
}

export type NewConnectionModel = {
  name: string
  display_name?: string
  type: ConnectionModelType
  dimension?: number
}

export type CreateConnectionModelsInput = {
  models: NewConnectionModel[]
}

export type CreateModelResultItem = {
  name: string
  id?: string
  ok: boolean
  error?: string
}

export type CreateModelsResult = {
  results: CreateModelResultItem[]
}

export type ModelPatchInput = {
  display_name?: string
  name?: string
  context_window?: number
  max_output_tokens?: number
  supports_vision?: boolean
  dimension?: number
  max_concurrency?: number
  /** Stored in bank_model_profile; only used by 昆小知 employee Q&A. */
  temperature?: number | null
  /** Stored in bank_model_profile; only used by 昆小知 employee Q&A. */
  top_p?: number | null
  spec?: Record<string, unknown>
  custom_headers?: Record<string, string>
  extra_config?: Record<string, string>
}

export type ModelPatchResult = {
  model?: ConnectionModel
  check?: ModelCheck
}

export type ModelUsageLibrary = {
  id: string
  name: string
  space?: string
  documents: number
  dimension?: number
}

export type ModelUsageDetail = {
  libraries: ModelUsageLibrary[]
  total: number
  default_for: UsageSlot[]
  long_term_memory?: unknown
}

export type ModelPolicy = {
  revision: number
  origin: 'bank' | 'builtin'
  defaults: Record<UsageSlot, string>
  checks: Record<string, ModelCheck>
}

export type EmbeddingChange = {
  from: string
  to: string
  acknowledged: true
}

export type SaveModelPolicyInput = {
  revision: number
  defaults: Record<UsageSlot, string>
  embedding_change?: EmbeddingChange
}

type Envelope<T> = { success: boolean; data?: T; message?: string }
type UnknownRecord = Record<string, unknown>

export class ModelServiceError extends Error {
  readonly status?: number
  readonly code?: string

  constructor(message: string, options: { status?: number; code?: string } = {}) {
    super(message)
    this.name = 'ModelServiceError'
    this.status = options.status
    this.code = options.code
  }
}

export class InUseConflictError extends ModelServiceError {
  readonly conflict: InUseConflict

  constructor(conflict: InUseConflict, message = '该连接仍被向量模型使用，无法修改。') {
    super(message, { status: 409, code: conflict.code })
    this.name = 'InUseConflictError'
    this.conflict = conflict
  }
}

function isRecord(value: unknown): value is UnknownRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim() !== ''
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function isNonNegativeInteger(value: unknown): value is number {
  return isFiniteNumber(value) && Number.isInteger(value) && value >= 0
}

function invalidPayload(): ModelServiceError {
  return new ModelServiceError('模型服务返回的数据格式无效，请稍后重试。')
}

function firstString(...values: unknown[]): string | undefined {
  for (const value of values) {
    if (typeof value === 'string' && value.trim() !== '') return value
  }
  return undefined
}

function errorStatus(reason: unknown): number | undefined {
  if (!isRecord(reason)) return undefined
  const response = isRecord(reason.response) ? reason.response : undefined
  const raw = reason.$httpStatus ?? reason.status ?? response?.status
  return typeof raw === 'number' && Number.isFinite(raw) ? raw : undefined
}

function errorCode(reason: unknown): string | undefined {
  if (!isRecord(reason)) return undefined
  const error = isRecord(reason.error) ? reason.error : undefined
  return firstString(reason.code, error?.code)
}

function errorMessage(reason: unknown): string {
  if (typeof reason === 'string') return reason
  if (!isRecord(reason)) return ''
  const error = isRecord(reason.error) ? reason.error : undefined
  return firstString(
    reason.message,
    typeof reason.error === 'string' ? reason.error : undefined,
    error?.message,
  ) ?? ''
}

/**
 * Parses the frozen 409 payload (§7.3) from the shapes the request interceptor
 * and the backend may produce: top-level, error.details, details, data, conflict.
 */
export function parseInUseConflict(value: unknown): InUseConflict | null {
  if (!isRecord(value)) return null
  const candidates: UnknownRecord[] = [value]
  const push = (candidate: unknown) => {
    if (isRecord(candidate)) candidates.push(candidate)
  }
  push(value.error)
  push(value.details)
  push(value.data)
  push(value.conflict)
  if (isRecord(value.error)) {
    push(value.error.details)
    push(value.error.data)
    push(value.error.conflict)
  }
  if (isRecord(value.data)) {
    push(value.data.details)
    push(value.data.conflict)
  }
  if (isRecord(value.conflict)) {
    push(value.conflict.details)
  }
  if (!candidates.some(candidate => candidate.code === 'embedding_in_use')) return null

  for (const candidate of candidates) {
    if (candidate.code !== undefined && candidate.code !== 'embedding_in_use') continue
    if (!Array.isArray(candidate.libraries)) continue
    const libraries: InUseConflict['libraries'] = []
    let valid = true
    for (const item of candidate.libraries) {
      if (!isRecord(item) || !isNonEmptyString(item.id) || typeof item.name !== 'string' ||
          !isNonNegativeInteger(item.documents)) {
        valid = false
        break
      }
      libraries.push({ id: item.id, name: item.name, documents: item.documents })
    }
    if (!valid) continue
    const rawTotal = candidate.total
    const total = isNonNegativeInteger(rawTotal) && rawTotal >= libraries.length ? rawTotal : libraries.length
    return { code: 'embedding_in_use', libraries, total }
  }
  return null
}

function normalizeError(reason: unknown): ModelServiceError {
  if (reason instanceof ModelServiceError) return reason
  const status = errorStatus(reason)
  const message = errorMessage(reason)
  const conflict = status === 409 ? parseInUseConflict(reason) : null
  if (conflict) return new InUseConflictError(conflict, message || undefined)
  return new ModelServiceError(message || '请求未完成，请稍后重试', { status, code: errorCode(reason) })
}

function unpack<T>(reply: unknown): T {
  if (!isRecord(reply) || reply.success !== true) {
    throw new ModelServiceError(firstString(isRecord(reply) ? reply.message : undefined) ?? '请求未完成，请稍后重试')
  }
  return reply.data as T
}

async function call<T>(request: () => Promise<unknown>, parse: (data: unknown) => T): Promise<T> {
  try {
    const reply = await request()
    return parse(unpack<unknown>(reply))
  } catch (reason) {
    throw normalizeError(reason)
  }
}

export function parseModelCheck(value: unknown): ModelCheck {
  if (!isRecord(value) || typeof value.ok !== 'boolean' || typeof value.at !== 'string' ||
      !Number.isFinite(Date.parse(value.at)) || !isFiniteNumber(value.latency_ms) || value.latency_ms < 0) {
    throw invalidPayload()
  }
  return { ok: value.ok, at: value.at, latency_ms: value.latency_ms }
}

export function parseConnectionModel(value: unknown): ConnectionModel {
  if (!isRecord(value) || !isNonEmptyString(value.id) || !isNonEmptyString(value.name) ||
      typeof value.display_name !== 'string' ||
      !CONNECTION_MODEL_TYPES.includes(value.type as ConnectionModelType) ||
      typeof value.status !== 'string' || !isRecord(value.usage) ||
      !isNonNegativeInteger(value.usage.libraries) ||
      !Array.isArray(value.usage.default_for) ||
      value.usage.default_for.some(slot => !USAGE_SLOTS.includes(slot as UsageSlot)) ||
      !Array.isArray(value.locked_fields) ||
      value.locked_fields.some(field => typeof field !== 'string')) {
    throw invalidPayload()
  }
  const result: ConnectionModel = {
    id: value.id,
    name: value.name,
    display_name: value.display_name,
    type: value.type as ConnectionModelType,
    status: value.status,
    usage: {
      libraries: value.usage.libraries,
      default_for: [...value.usage.default_for] as UsageSlot[],
    },
    locked_fields: [...value.locked_fields] as string[],
  }
  if (typeof value.deletable === 'boolean') result.deletable = value.deletable
  for (const key of ['dimension', 'context_window', 'max_output_tokens', 'temperature'] as const) {
    const field = value[key]
    if (field === undefined || field === null) continue
    if (!isFiniteNumber(field)) throw invalidPayload()
    result[key] = field
  }
  if (value.check !== undefined && value.check !== null) {
    result.check = parseModelCheck(value.check)
  }
  return result
}

export function parseConnection(value: unknown): Connection {
  if (!isRecord(value) || !isNonEmptyString(value.id) ||
      value.scope !== 'bank' ||
      typeof value.provider !== 'string' || typeof value.display_name !== 'string' ||
      typeof value.base_url !== 'string' || typeof value.models_url !== 'string' ||
      typeof value.enabled !== 'boolean' || typeof value.key_configured !== 'boolean' ||
      typeof value.editable !== 'boolean' || !Array.isArray(value.models)) {
    throw invalidPayload()
  }
  const result: Connection = {
    id: value.id,
    scope: value.scope,
    provider: value.provider,
    display_name: value.display_name,
    base_url: value.base_url,
    models_url: value.models_url,
    enabled: value.enabled,
    key_configured: value.key_configured,
    editable: value.editable,
    models: value.models.map(parseConnectionModel),
  }
  if (typeof value.deletable === 'boolean') result.deletable = value.deletable
  for (const key of ['key_set_at', 'last_fetch_at'] as const) {
    const field = value[key]
    if (field === undefined || field === null) continue
    if (typeof field !== 'string') throw invalidPayload()
    result[key] = field
  }
  return result
}

function parseConnectionPayload(value: unknown): Connection {
  if (isRecord(value) && isRecord(value.connection)) return parseConnection(value.connection)
  return parseConnection(value)
}

export function parseConnections(value: unknown): Connection[] {
  const list = Array.isArray(value)
    ? value
    : isRecord(value) && Array.isArray(value.connections)
      ? value.connections
      : isRecord(value) && Array.isArray(value.items)
        ? value.items
        : null
  if (!list) throw invalidPayload()
  return list.map(parseConnection)
}

function parseCredentialTargets(raw: unknown): CredentialSyncModel[] {
  if (!Array.isArray(raw)) return []
  const targets: CredentialSyncModel[] = []
  const seen = new Set<string>()
  for (const item of raw) {
    let target: CredentialSyncModel | null = null
    if (isNonEmptyString(item)) {
      target = { id: item, name: item }
    } else if (isRecord(item)) {
      const id = firstString(item.id, item.model_id, item.name)
      if (id) {
        const name = firstString(item.name, item.display_name, item.model_name, id)!
        target = { id, name }
        const displayName = firstString(item.display_name)
        if (displayName) target.display_name = displayName
      }
    }
    if (!target || seen.has(target.id)) continue
    seen.add(target.id)
    targets.push(target)
  }
  return targets
}

function parseCredentialResults(raw: unknown): CredentialSyncResultItem[] {
  if (!Array.isArray(raw)) return []
  return raw.map(item => {
    if (!isRecord(item) || typeof item.ok !== 'boolean') throw invalidPayload()
    const modelId = firstString(item.model_id, item.id, item.name, item.display_name)
    if (!modelId) throw invalidPayload()
    const result: CredentialSyncResultItem = { model_id: modelId, ok: item.ok }
    const name = firstString(item.name, item.display_name, item.model_name)
    if (name) result.name = name
    const nestedError = isRecord(item.error) ? item.error : undefined
    const error = firstString(item.error, item.message, nestedError?.message)
    if (error) result.error = error
    return result
  })
}

function looksLikeConnection(value: UnknownRecord): boolean {
  return typeof value.id === 'string' && value.scope === 'bank' &&
    Array.isArray(value.models) && typeof value.base_url === 'string'
}

export function parseConnectionUpdateResult(value: unknown): ConnectionUpdateResult {
  if (!isRecord(value)) throw invalidPayload()
  let connection: Connection | undefined
  if (value.connection !== undefined && value.connection !== null) {
    connection = parseConnection(value.connection)
  } else if (looksLikeConnection(value)) {
    connection = parseConnection(value)
  }
  const sync = isRecord(value.credential_sync) ? value.credential_sync : undefined
  const explicitTargets = value.credential_models ?? sync?.models ?? sync?.credential_models
  const targetSource = explicitTargets !== undefined
    ? explicitTargets
    : (value.requires_confirmation === true || (!connection && value.models !== undefined))
      ? value.models
      : value.confirm_models
  const credentialModels = parseCredentialTargets(targetSource)
  const rawResults = value.results ?? sync?.results ?? value.credential_results
  const results = parseCredentialResults(rawResults)
  const failed = results.filter(item => !item.ok)
  const requiresConfirmation = value.requires_confirmation === true ||
    (sync?.requires_confirmation === true) ||
    (!connection && credentialModels.length > 0 && results.length === 0)
  const result: ConnectionUpdateResult = {
    requires_confirmation: requiresConfirmation,
    credential_models: credentialModels,
    results,
    failed,
  }
  if (connection) result.connection = connection
  return result
}

export function parseDiscoverResult(value: unknown): DiscoverResult {
  let list: unknown[]
  let truncated = false
  const purposes: Record<string, string> = {}
  if (Array.isArray(value)) {
    list = value
  } else if (isRecord(value) && Array.isArray(value.models)) {
    list = value.models
    truncated = value.truncated === true
    if (isRecord(value.purposes)) {
      for (const [name, purpose] of Object.entries(value.purposes)) {
        if (isNonEmptyString(name) && typeof purpose === 'string' && purpose.trim() !== '') {
          purposes[name] = purpose
        }
      }
    }
  } else {
    throw invalidPayload()
  }
  const models: string[] = []
  const seen = new Set<string>()
  for (const item of list) {
    let name = ''
    let declared = ''
    if (typeof item === 'string') {
      name = item
    } else if (isRecord(item)) {
      name = firstString(item.name, item.id) ?? ''
      declared = firstString(item.type, item.purpose) ?? ''
    }
    if (!isNonEmptyString(name) || seen.has(name)) continue
    seen.add(name)
    models.push(name)
    if (declared && purposes[name] === undefined) purposes[name] = declared
  }
  return { models, purposes, truncated }
}

function parseCandidateCheckResult(value: unknown): CandidateCheckResult {
  if (!isRecord(value) || typeof value.ok !== 'boolean') throw invalidPayload()
  const result: CandidateCheckResult = { ok: value.ok }
  if (isFiniteNumber(value.dimension) && value.dimension > 0) result.dimension = value.dimension
  if (typeof value.reason === 'string') result.reason = value.reason
  return result
}

export function parseCreateModelsResult(value: unknown): CreateModelsResult {
  const list = Array.isArray(value)
    ? value
    : isRecord(value) && Array.isArray(value.results)
      ? value.results
      : isRecord(value) && Array.isArray(value.items)
        ? value.items
        : null
  if (!list) throw invalidPayload()
  const results = list.map(item => {
    if (!isRecord(item) || typeof item.name !== 'string' || typeof item.ok !== 'boolean') {
      throw invalidPayload()
    }
    const result: CreateModelResultItem = { name: item.name, ok: item.ok }
    const id = firstString(item.id, item.model_id)
    if (id) result.id = id
    const nestedError = isRecord(item.error) ? item.error : undefined
    const error = firstString(item.error, item.message, nestedError?.message)
    if (error) result.error = error
    return result
  })
  return { results }
}

export function parseModelPatchResult(value: unknown): ModelPatchResult {
  if (!isRecord(value)) return {}
  const result: ModelPatchResult = {}
  const modelSource = isRecord(value.model) ? value.model : value
  if (looksLikeConnectionModel(modelSource)) {
    result.model = parseConnectionModel(modelSource)
  }
  const checkSource = value.check !== undefined ? value.check : value
  if (isRecord(checkSource) && typeof checkSource.ok === 'boolean' &&
      typeof checkSource.at === 'string' && typeof checkSource.latency_ms === 'number') {
    result.check = parseModelCheck(checkSource)
  }
  return result
}

function looksLikeConnectionModel(value: UnknownRecord): boolean {
  return typeof value.id === 'string' && typeof value.name === 'string' &&
    typeof value.type === 'string' && isRecord(value.usage)
}

export function parseModelUsageDetail(value: unknown): ModelUsageDetail {
  if (!isRecord(value)) throw invalidPayload()
  const rawLibraries = Array.isArray(value.libraries)
    ? value.libraries
    : Array.isArray(value.knowledge_bases)
      ? value.knowledge_bases
      : null
  if (!rawLibraries) throw invalidPayload()
  const libraries: ModelUsageLibrary[] = rawLibraries.map(item => {
    if (!isRecord(item) || !isNonEmptyString(item.id) || typeof item.name !== 'string') {
      throw invalidPayload()
    }
    const documentsValue = item.documents ?? item.document_count ?? 0
    if (!isNonNegativeInteger(documentsValue)) throw invalidPayload()
    const library: ModelUsageLibrary = { id: item.id, name: item.name, documents: documentsValue }
    if (typeof item.space === 'string') library.space = item.space
    const dimension = item.dimension ?? item.vector_dimension
    if (dimension !== undefined && dimension !== null) {
      if (!isFiniteNumber(dimension)) throw invalidPayload()
      library.dimension = dimension
    }
    return library
  })
  const totalSource = value.total ?? value.knowledge_base_total
  const total = isNonNegativeInteger(totalSource) && totalSource >= libraries.length
    ? totalSource
    : libraries.length
  const rawDefaults = Array.isArray(value.default_for)
    ? value.default_for
    : isRecord(value.usage) && Array.isArray(value.usage.default_for)
      ? value.usage.default_for
      : []
  const defaultFor = rawDefaults.filter((slot): slot is UsageSlot => USAGE_SLOTS.includes(slot as UsageSlot))
  const detail: ModelUsageDetail = { libraries, total, default_for: [...new Set(defaultFor)] }
  if (value.long_term_memory !== undefined) detail.long_term_memory = value.long_term_memory
  return detail
}

export function parseModelPolicy(value: unknown): ModelPolicy {
  if (!isRecord(value) || !isNonNegativeInteger(value.revision) ||
      (value.origin !== 'bank' && value.origin !== 'builtin') ||
      !isRecord(value.defaults)) {
    throw invalidPayload()
  }
  const defaults = value.defaults
  if (USAGE_SLOTS.some(slot => typeof defaults[slot] !== 'string')) throw invalidPayload()
  const checks: Record<string, ModelCheck> = {}
  if (isRecord(value.checks)) {
    for (const [id, check] of Object.entries(value.checks)) {
      try {
        checks[id] = parseModelCheck(check)
      } catch {
        // Ignore stale/malformed check entries, matching the existing policy page.
      }
    }
  }
  return {
    revision: value.revision,
    origin: value.origin,
    defaults: {
      text: defaults.text as string,
      embedding: defaults.embedding as string,
      rerank: defaults.rerank as string,
    },
    checks,
  }
}

async function listConnections(signal?: AbortSignal): Promise<Connection[]> {
  return call(
    () => get<Envelope<unknown>>(modelServicePaths.connections, { signal }),
    parseConnections,
  )
}

async function createConnection(input: CreateConnectionInput, signal?: AbortSignal): Promise<Connection> {
  return call(
    () => post<Envelope<unknown>>(modelServicePaths.connections, input, { signal }),
    parseConnectionPayload,
  )
}

async function updateConnection(
  id: string,
  input: UpdateConnectionInput,
  signal?: AbortSignal,
): Promise<ConnectionUpdateResult> {
  return call(
    () => put<Envelope<unknown>>(modelServicePaths.connection(id), input, { signal }),
    parseConnectionUpdateResult,
  )
}

async function deleteConnection(id: string): Promise<void> {
  await call(
    () => del<Envelope<unknown>>(modelServicePaths.connection(id)),
    () => undefined,
  )
}

async function discover(
  id: string,
  input: { api_key?: string } = {},
  signal?: AbortSignal,
): Promise<DiscoverResult> {
  return call(
    () => post<Envelope<unknown>>(modelServicePaths.discover(id), input, { signal }),
    parseDiscoverResult,
  )
}

async function checkCandidate(
  id: string,
  input: CandidateCheckInput,
  signal?: AbortSignal,
): Promise<CandidateCheckResult> {
  return call(
    () => post<Envelope<unknown>>(modelServicePaths.candidateCheck(id), input, { signal }),
    parseCandidateCheckResult,
  )
}

async function createModels(
  id: string,
  input: CreateConnectionModelsInput | NewConnectionModel[],
  signal?: AbortSignal,
): Promise<CreateModelsResult> {
  const body = Array.isArray(input) ? { models: input } : input
  return call(
    () => post<Envelope<unknown>>(modelServicePaths.models(id), body, { signal }),
    parseCreateModelsResult,
  )
}

async function patchModel(
  id: string,
  input: ModelPatchInput,
  signal?: AbortSignal,
): Promise<ModelPatchResult> {
  return call(
    () => patch<Envelope<unknown>>(modelServicePaths.model(id), input, { signal }),
    parseModelPatchResult,
  )
}

async function getModelUsage(id: string, signal?: AbortSignal): Promise<ModelUsageDetail> {
  return call(
    () => get<Envelope<unknown>>(modelServicePaths.modelUsage(id), { signal }),
    parseModelUsageDetail,
  )
}

async function checkModel(id: string, signal?: AbortSignal): Promise<ModelCheck> {
  return call(
    () => post<Envelope<unknown>>(modelServicePaths.modelCheck, { id }, { signal }),
    parseModelCheck,
  )
}

async function getModelPolicy(signal?: AbortSignal): Promise<ModelPolicy> {
  return call(
    () => get<Envelope<unknown>>(modelServicePaths.policy, { signal }),
    parseModelPolicy,
  )
}

async function saveModelPolicy(input: SaveModelPolicyInput, signal?: AbortSignal): Promise<ModelPolicy> {
  return call(
    () => put<Envelope<unknown>>(modelServicePaths.policy, input, { signal }),
    parseModelPolicy,
  )
}

export const bankModelService = {
  listConnections,
  createConnection,
  updateConnection,
  deleteConnection,
  discover,
  checkCandidate,
  createModels,
  patchModel,
  getModelUsage,
  checkModel,
  getModelPolicy,
  saveModelPolicy,
}

export {
  listConnections,
  createConnection,
  updateConnection,
  deleteConnection,
  discover,
  checkCandidate,
  createModels,
  patchModel,
  getModelUsage,
  checkModel,
  getModelPolicy,
  saveModelPolicy,
}
