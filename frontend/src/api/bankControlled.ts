import { get, post, postUpload } from '@/utils/request'

export type ControlledDepartment = { id: string; name?: string }
export type ControlledWorkspace = {
  // The server field can_read is a library Catalog grant, not document read permission.
  kb_id: string; name: string; can_read: boolean; can_author: boolean; can_review: boolean
  department?: ControlledDepartment; cross_department: boolean
  catalog_expires_at?: string; author_expires_at?: string; review_expires_at?: string
  /** Workspace that owns the library; set when it differs from the caller's active one. */
  tenant_id?: number
}
export type ControlledIdentity = {
  tenant_id: number; policy_revision: number; employee: boolean; administrator: boolean
  department_administrator?: boolean
  department?: ControlledDepartment; ordinary_scoped_search: boolean
}
export type SourcePin = {
  document_id: string; title: string; publication_version: number; policy_version: number
  chunk_id?: string; chunk_version?: number; excerpt?: string
}
export type ControlledText = SourcePin & {
  text: string; representation: 'derived_text'; page: number; has_next: boolean; truncated: boolean
}
export type PublicationAction = 'submit' | 'approve' | 'return' | 'withdraw' | 'reconcile'
export type ControlledDraft = {
  record_id: string; version: number; revision: number; author_id: string; reviewer_id: string
  status: string; title: string; content?: string; reason?: string; effective_at?: string; expires_at?: string
  active: boolean; allowed_actions: PublicationAction[]
  source_kind?: 'manual' | 'txt' | 'markdown'; source_name?: string
}
export type ControlledQueue = { can_author: boolean; can_upload_text: boolean; rows: ControlledDraft[] }

const access = '/api/v1/bank/access'
const reading = '/api/v1/bank/reading'
const id = encodeURIComponent
const scopedDrafts = (kb: string) => '/api/v1/knowledge-bases/' + id(requireIdentifier(kb)) + '/bank-publication'

function object(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) return value as Record<string, unknown>
  throw new Error('Controlled service returned an unexpected object')
}
function array(value: unknown): unknown[] {
  if (Array.isArray(value)) return value
  throw new Error('Controlled service returned an unexpected list')
}
function data(value: unknown): unknown {
  const response = object(value)
  if (response.success !== true) throw new Error('Controlled service did not confirm success')
  return response.data
}
function requireText(value: unknown) {
  if (typeof value !== 'string') throw new Error('Controlled service returned invalid text')
  return value
}
function optionalText(value: unknown) {
  return typeof value === 'string' ? value : undefined
}
function requireIdentifier(value: unknown) {
  const out = requireText(value)
  if (!/^[a-zA-Z0-9_-]{1,256}$/.test(out)) throw new Error('Controlled service returned an invalid identifier')
  return out
}
function optionalDepartment(value: unknown): ControlledDepartment | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return
  const row = value as Record<string, unknown>
  if (typeof row.id !== 'string' || !row.id.trim()) return
  const name = typeof row.name === 'string' ? row.name.trim() : ''
  return { id: row.id, ...(name ? { name } : {}) }
}
function optionalExpiry(value: unknown, permitted: boolean) {
  if (permitted && typeof value === 'string' &&
      /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(value) &&
      Number.isFinite(Date.parse(value))) return value
}
function integer(value: unknown, min = 1) {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < min) {
    throw new Error('Controlled service returned an invalid version')
  }
  return value
}
function source(value: unknown): SourcePin {
  const x = object(value)
  return {
    document_id: requireIdentifier(x.document_id), title: requireText(x.title),
    publication_version: integer(x.publication_version), policy_version: integer(x.policy_version),
    ...(x.chunk_id ? { chunk_id: requireIdentifier(x.chunk_id), chunk_version: integer(x.chunk_version, 0) } : {}),
    ...(typeof x.excerpt === 'string' ? { excerpt: x.excerpt } : {}),
  }
}
function draft(value: unknown): ControlledDraft {
  const x = object(value)
  const allowed_actions: PublicationAction[] = []
  if (x.can_submit === true) allowed_actions.push('submit')
  if (x.can_review === true) allowed_actions.push('approve', 'return')
  if (x.can_reconcile === true) allowed_actions.push('reconcile')
  if (x.can_withdraw === true) allowed_actions.push('withdraw')
  return {
    record_id: requireIdentifier(x.record_id), version: integer(x.version), revision: integer(x.revision),
    author_id: requireIdentifier(x.author_id), reviewer_id: requireIdentifier(x.reviewer_id),
    title: requireText(x.title), status: requireText(x.status),
    content: optionalText(x.content), reason: optionalText(x.reason), effective_at: optionalText(x.effective_at),
    expires_at: optionalText(x.expires_at), allowed_actions, active: x.active === true,
    source_kind: x.source_kind === 'manual' || x.source_kind === 'txt' || x.source_kind === 'markdown' ? x.source_kind : undefined,
    source_name: x.source_kind === 'txt' || x.source_kind === 'markdown' ? optionalText(x.source_name) : undefined,
  }
}

export function controlledHttpStatus(error: unknown): number | undefined {
  const x = error as { $httpStatus?: unknown; status?: unknown } | null
  const n = x?.$httpStatus ?? x?.status
  return typeof n === 'number' ? n : undefined
}

// A department library lives in the workspace of the administrator who created it.
// Colleagues who are members of that workspace reach it by naming it in
// X-Tenant-ID; the server re-checks membership and policy on every request.
const libraryWorkspace = new Map<string, string>()
const libraryHeader = (kb: string): Record<string, string> => {
  const tenant = libraryWorkspace.get(kb)
  return tenant ? { 'X-Tenant-ID': tenant } : {}
}
const inWorkspace = (tenant?: number | string) => (tenant ? { headers: { 'X-Tenant-ID': String(tenant) } } : {})
const forLibrary = (kb: string) => {
  const headers = libraryHeader(kb)
  return Object.keys(headers).length ? { headers } : {}
}
/** Workspace that owns a library, if it was learned from a cross-workspace listing. */
export function libraryWorkspaceOf(kb: string): string | undefined { return libraryWorkspace.get(kb) }
export function forgetLibraryWorkspaces() { libraryWorkspace.clear() }

/**
 * Controlled libraries the caller may use in any workspace they belong to. A
 * workspace that cannot be read is skipped rather than failing the whole list;
 * libraries are attributed to the first workspace that grants them.
 */
export async function getControlledWorkspacesAcross(tenants: Array<number | string>, signal?: AbortSignal): Promise<ControlledWorkspace[]> {
  const unique = [...new Set(tenants.map(String).filter(Boolean))]
  const lists = await Promise.all(unique.map(async tenant => {
    try { return { tenant, rows: await getControlledWorkspaces(signal, tenant) } }
    catch (err) { if (signal?.aborted) throw err; return { tenant, rows: [] as ControlledWorkspace[] } }
  }))
  const seen = new Set<string>(), out: ControlledWorkspace[] = []
  for (const { tenant, rows } of lists) {
    for (const row of rows) {
      if (seen.has(row.kb_id)) continue
      seen.add(row.kb_id)
      libraryWorkspace.set(row.kb_id, tenant)
      out.push({ ...row, tenant_id: Number(tenant) })
    }
  }
  return out
}

export async function getControlledIdentity(signal?: AbortSignal, tenant?: number | string): Promise<ControlledIdentity> {
  const x = object(data(await get(access + '/whoami', { signal, ...inWorkspace(tenant) })))
  return {
    tenant_id: integer(x.tenant_id), policy_revision: integer(x.policy_revision, 0),
    employee: x.employee === true, administrator: x.administrator === true,
    department_administrator: x.employee === true && x.department_administrator === true,
    department: x.employee === true ? optionalDepartment(x.department) : undefined,
    ordinary_scoped_search: x.ordinary_scoped_search === true,
  }
}
export async function getControlledWorkspaces(signal?: AbortSignal, tenant?: number | string): Promise<ControlledWorkspace[]> {
  return array(data(await get(access + '/workspaces', { signal, ...inWorkspace(tenant) }))).map(value => {
    const x = object(value)
    return {
      kb_id: requireIdentifier(x.kb_id), name: requireText(x.name), can_read: x.can_read === true,
      can_author: x.can_author === true, can_review: x.can_review === true,
      department: optionalDepartment(x.department), cross_department: x.cross_department === true,
      catalog_expires_at: optionalExpiry(x.catalog_expires_at, x.can_read === true),
      author_expires_at: optionalExpiry(x.author_expires_at, x.can_author === true),
      review_expires_at: optionalExpiry(x.review_expires_at, x.can_review === true),
    }
  }).filter(x => x.can_read || x.can_author || x.can_review)
}

export async function getMatchedControlledScope(tenantId: number | string, signal?: AbortSignal) {
  const [identity, workspaces] = await Promise.all([getControlledIdentity(signal, tenantId), getControlledWorkspaces(signal, tenantId)])
  if (signal?.aborted || String(identity.tenant_id) !== String(tenantId)) {
    // Do not display scoped metadata if the server's identity receipt does
    // not match the workspace selected when the request started.
    throw new Error('Controlled scope could not be confirmed for the active workspace')
  }
  return { identity, workspaces }
}

/** Read projection only: not a trusted-directory role or an entitlement to download originals. */
export async function getBankReadingCatalog(signal?: AbortSignal): Promise<{kb_id:string;title:string;controlled:true}[]> {
  return array(data(await get(reading + '/catalog', {signal}))).map(object).filter(x => x.controlled === true).map(x => ({
    kb_id:requireIdentifier(x.kb_id), title:requireText(x.title), controlled:true as const,
  }))
}

const scopedReading = (kb: string) => reading + '/' + id(requireIdentifier(kb))
export async function getControlledSources(kb: string, signal?: AbortSignal): Promise<SourcePin[]> {
  return array(data(await get(scopedReading(kb) + '/sources', { signal, ...forLibrary(kb) }))).map(source)
}
export async function searchControlledSources(kb: string, query: string, signal?: AbortSignal): Promise<SourcePin[]> {
  return array(data(await post(scopedReading(kb) + '/search', { query }, { signal, ...forLibrary(kb) }))).map(source)
}
export async function getControlledText(kb: string, pin: SourcePin, page: number, signal?: AbortSignal): Promise<ControlledText> {
  const base = scopedReading(kb) + '/sources/' + id(requireIdentifier(pin.document_id))
  const chunk = pin.chunk_id
  const route = chunk ? base + '/citations/' + id(requireIdentifier(chunk)) : base
  const params = {
    version: integer(pin.publication_version), policy: integer(pin.policy_version),
    ...(chunk ? { chunk_version: integer(pin.chunk_version, 0) } : { page: integer(page) }),
  }
  const x = object(data(await get(route, { signal, params, ...forLibrary(kb) })))
  const returned = source(x)
  if (x.representation !== 'derived_text' || returned.document_id !== pin.document_id ||
      returned.publication_version !== pin.publication_version || returned.policy_version !== pin.policy_version ||
      (chunk && (returned.chunk_id !== chunk || returned.chunk_version !== pin.chunk_version))) {
    throw new Error('Controlled source no longer matches its approved reference')
  }
  return {
    ...returned, text: requireText(x.text), representation: 'derived_text',
    page: chunk ? 1 : integer(x.page), has_next: x.has_next === true, truncated: x.truncated === true,
  }
}

export async function getControlledQueue(kb: string, signal?: AbortSignal): Promise<ControlledQueue> {
  const x = object(data(await get(scopedDrafts(kb), { signal, ...forLibrary(kb) })))
  return { can_author: x.can_author === true, can_upload_text: x.can_author === true && x.can_upload_text === true, rows: array(x.rows).map(draft) }
}
export interface ControlledReviewer { user_id: string; name: string; employee_id: string }
/** Colleagues the current policy lets review this library; a picker hint, re-checked on every action. */
export async function getControlledReviewers(kb: string, signal?: AbortSignal): Promise<ControlledReviewer[]> {
  return array(data(await get(scopedDrafts(kb) + '/reviewers', { signal, ...forLibrary(kb) }))).map((value) => {
    const x = object(value)
    return {
      user_id: requireIdentifier(String(x.user_id ?? '')),
      name: typeof x.name === 'string' ? x.name : '',
      employee_id: typeof x.employee_id === 'string' ? x.employee_id : '',
    }
  })
}
export async function createControlledDraft(kb: string, payload: {
  title: string; content: string; reviewer_id: string; record_id?: string
}, idempotencyKey: string, signal?: AbortSignal) {
  await unpackMutation(scopedDrafts(kb), {
    title: payload.title, content: payload.content, reviewer_id: requireIdentifier(payload.reviewer_id),
    ...(payload.record_id ? { record_id: requireIdentifier(payload.record_id) } : {}),
  }, { headers: { 'Idempotency-Key': idempotencyKey, ...libraryHeader(kb) }, signal })
}
export async function uploadControlledDraft(kb: string, payload: {
  title: string; reviewer_id: string; record_id?: string
}, file: File, idempotencyKey: string, signal?: AbortSignal) {
  const form = new FormData()
  form.append('metadata', JSON.stringify({
    title: payload.title, reviewer_id: requireIdentifier(payload.reviewer_id),
    ...(payload.record_id ? { record_id: requireIdentifier(payload.record_id) } : {}),
  }))
  form.append('file', file)
  data(await postUpload(scopedDrafts(kb), form, undefined, {
    headers: { 'Idempotency-Key': idempotencyKey, ...libraryHeader(kb) }, signal,
  }))
}
export async function performPublicationAction(kb: string, row: ControlledDraft, action: PublicationAction,
  reason: string, signal?: AbortSignal) {
  const endpoint = scopedDrafts(kb) + '/' + id(requireIdentifier(row.record_id)) + '/versions/' + integer(row.version) + '/' + action
  await unpackMutation(endpoint, { expected_revision: integer(row.revision), ...(reason ? { reason } : {}) }, { signal, ...forLibrary(kb) })
}
async function unpackMutation(path: string, contents: Record<string, unknown>, options: object) {
  data(await post(path, contents, options))
}
