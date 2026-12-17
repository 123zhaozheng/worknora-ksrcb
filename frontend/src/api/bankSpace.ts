// Typed client for docs/bank/space-sharing-contract.md. Shared by every page;
// change it only together with the contract.
import { ref } from 'vue'
import { del, get, patch, post, put } from '@/utils/request'

export type Space = 'personal' | 'department' | 'plaza'
export type AnswerDocument = {
  id: string; kb_id: string; title: string; library: string; readable: boolean
  department?: string; version?: string; number?: string; revision: number; updated_at: string
  classification?: string; overdue?: boolean; valid_through?: string
}
export type AnswerCitation = {
  document_id: string; chunk_id: string; chunk_index: number; revision: number
  start: number; end: number; sentence: string
}
export type Feedback = '有帮助' | '需改进'
export type Answer = {
  id: string; question: string; scope: Space | 'all'; time: string
  outcome: 'answer' | 'related' | 'none' | 'unavailable'
  documents: AnswerDocument[]; retrieved?: AnswerDocument[]; citations: AnswerCitation[]; feedback?: Feedback
  generated_answer?: string
  partial: boolean; degraded: boolean; watermarked: boolean
  rerank_outcome?: string
  retrieval?: { mode: string; top_k: number; revision: number }
  rerank_model?: { name?: string; source: string }
  parts?: { field?: string; citations: number[] }[]
  classification?: string; unclassified?: boolean; mixed?: boolean; print_restricted?: boolean
}
export type AnswerStreamKind = 'progress' | 'governance' | 'segment' | 'final' | 'interrupted' | 'error'
export type AnswerStreamEvent = {
  request_id: string
  seq: number
  kind: AnswerStreamKind
  message?: string
  answer?: Answer
}
export type AnswerStreamInput = {
  query: string
  scope: Space | 'all'
  request_id: string
  session_id?: string
}
export type AnswerStreamOptions = {
  signal?: AbortSignal
  onEvent?: (event: AnswerStreamEvent) => void
}
export class AnswerStreamError extends Error {
  readonly kind: AnswerStreamKind
  readonly status?: number
  constructor(message: string, kind: AnswerStreamKind = 'error', status?: number) {
    super(message)
    this.name = 'AnswerStreamError'
    this.kind = kind
    this.status = status
  }
}
export type GrantLevel = 'search_only' | 'read' | 'download' | 'edit'
export type AccessLevel = GrantLevel | 'manage'
export type SubjectType = 'user' | 'group' | 'department' | 'plaza'
export type RequestKind = 'department_share' | 'plaza_publish'
export type ApprovalKind = 'registration' | RequestKind
export type RequestStatus = 'pending' | 'approved' | 'rejected' | 'withdrawn'
export type ApproverKind = 'department_admin' | 'system_admin'

export const GRANT_LEVELS: readonly GrantLevel[] = ['search_only', 'read', 'download', 'edit']
const RANK: Record<AccessLevel, number> = { search_only: 1, read: 2, download: 3, edit: 4, manage: 5 }
export const atLeast = (have: AccessLevel | undefined | null, need: AccessLevel) => !!have && RANK[have] >= RANK[need]
export const PLAZA_CATEGORIES = ['制度规章', '产品手册', '合规风控', '科技运维', '培训资料', '其他'] as const

export type Dept = { id: string; name: string }
export type Person = { user_id: string; name: string }
export type Me = {
  user_id: string; name: string; email: string; department: Dept | null; is_system_admin: boolean
  administered_departments: Dept[]; pending_approvals: number
}
export type ShareState = { grant_count: number; department: 'none' | 'pending' | 'shared'; plaza: 'none' | 'pending' | 'published' }
export type LibrarySummary = {
  kb_id: string; name: string; description: string; type: 'document' | 'faq'; space: Space
  owner: { user_id?: string; name: string; department_name?: string }
  document_count: number; updated_at: string; my_level: AccessLevel; watermark: boolean; category?: string
  share_state: ShareState
  classified?: boolean; review_enabled?: boolean
}
export type Section = { total: number; items: LibrarySummary[] }
export type Overview = { personal: Section; department: Section & { department: Dept | null }; plaza: Section; recent: LibrarySummary[] }
export type LibraryQuery = { space: Space; q?: string; category?: string; sort?: 'updated' | 'popular' | 'name'; page?: number; page_size?: number }
export type Paged<T> = { total: number; items: T[] }
export type MyAccess = {
  level: AccessLevel; watermark: boolean; can_preview: boolean; can_download: boolean; can_edit: boolean; can_manage: boolean; has_managed?: boolean
  can_govern?: boolean; native_only?: boolean; notices?: boolean; labels?: string[]; output?: boolean; parsed_only?: boolean; can_print?: boolean
}
export type DocumentNotice = {
  revision: number; config_revision: number; classification?: string
  review?: { owner?: string; last?: string; next?: string; overdue: boolean }
  sensitive?: { status: 'complete' | 'pending' | 'partial' | 'failed'; identity: number; bank_card: number }
}
export type Grant = {
  id: string; subject: { type: SubjectType; id: string; name: string; detail?: string }
  level: GrantLevel; watermark: boolean; reshare: boolean; category?: string; created_by_name: string; created_at: string
}
export type TimelineStep = { label: string; actor_name?: string; at?: string; state: 'done' | 'current' | 'waiting' | 'rejected' }
export type PlazaDocument = { id: string; title: string; revision: number; updated_at: string }
export type ShareRequest = {
  documents?: PlazaDocument[]; is_append?: boolean
  id: string; kind: RequestKind; status: RequestStatus
  kb: { id: string; name: string; document_count: number; owner_name: string }
  applicant: { user_id: string; name: string; department_name?: string }
  target: { department_id?: string; department_name?: string; member_count?: number }
  level: GrantLevel; watermark: boolean; reshare: boolean; category?: string; note?: string
  decided_level?: GrantLevel; comment?: string; approver: { kind: ApproverKind; names: string[] }
  escalated: boolean; created_at: string; decided_at?: string; decided_by_name?: string; timeline: TimelineStep[]
}
export type LibraryAccess = {
  kb_id: string; name: string; space: Space; my_level: AccessLevel; can_manage: boolean; can_reshare: boolean
  grants: Grant[]; department_request: ShareRequest | null; plaza_request: ShareRequest | null
  policy: { plaza_max_level: GrantLevel; plaza_watermark: boolean }
}
export type GrantInput = { subject_type: 'user' | 'group'; subject_id: string; level: GrantLevel; watermark: boolean; reshare: boolean }
export type ShareRequestInput = {
  documents?: Pick<PlazaDocument, 'id' | 'revision' | 'updated_at'>[]
  target: 'department' | 'plaza'; department_id?: string; level: GrantLevel; watermark: boolean; reshare: boolean; category?: string; note?: string
}
export type DirectoryUser = { user_id: string; name: string; email: string; department_name?: string }
export type DirectoryDepartment = { id: string; name: string; member_count: number; admins: Person[] }
export type GroupRole = 'owner' | 'maintainer' | 'member'
export type GroupSummary = { id: string; name: string; member_count: number; my_role: GroupRole; owner_name: string; updated_at: string }
export type GroupDetail = {
  id: string; name: string; owner: Person & { department_name?: string }; my_role: GroupRole; created_at: string
  members: { user_id: string; name: string; department_name?: string; role: 'maintainer' | 'member' }[]
  libraries: { kb_id: string; name: string; level: GrantLevel }[]
}
export type ApprovalBox = 'todo' | 'mine' | 'done'
export type ApprovalItem = {
  id: string; kind: ApprovalKind; status: RequestStatus; title: string
  applicant: { user_id?: string; name: string; department_name?: string }
  target_name?: string; level?: GrantLevel; created_at: string; escalated: boolean
}
export type ApprovalList = { counts: { todo: number; registration: number; department_share: number; plaza_publish: number }; items: ApprovalItem[] }
export type RegistrationDetail = {
  id: string; kind: 'registration'; status: RequestStatus; username: string; email: string; department: Dept
  approver: { kind: ApproverKind; names: string[] }; escalated: boolean; created_at: string; decided_at?: string; comment?: string; timeline: TimelineStep[]
}
export type ApprovalDetail = ShareRequest | RegistrationDetail
export type ApproveInput = { comment?: string; level?: GrantLevel; watermark?: boolean; allow_download?: boolean }
export type RegistrationOptions = { stage: 'first_admin' | 'employee' | 'setup_locked'; requires_approval: boolean; departments: (Dept & { has_admin: boolean })[] }
export type RegistrationResult = {
  success: boolean; registration_status: 'first_admin' | 'active' | 'pending'; application_id?: string
  approver?: { kind: ApproverKind; department_name?: string }
}
export type ApplicationStatus = {
  id: string; status: 'pending' | 'approved' | 'rejected'; username: string; department_name: string
  approver: { kind: ApproverKind; department_name?: string }; created_at: string; decided_at?: string; comment?: string
}
export type BankSettings = {
  registration_requires_approval: boolean; approver_rule: 'department_first' | 'system_admin_only'
  escalate_after_days: 0 | 1 | 2 | 3 | 5 | 7; plaza_max_level: Exclude<GrantLevel, 'edit'>; plaza_watermark: boolean
  department_default_level: Exclude<GrantLevel, 'edit'>
}
export type AdminDepartment = { id: string; name: string; enabled: boolean; member_count: number; admins: Person[] }
export type MemberRole = 'system' | 'department' | 'member'
export type MemberStatus = 'active' | 'inactive'
export type AdminMember = {
  user_id: string; name: string; email: string; department: Dept | null; is_system_admin: boolean
  is_department_admin: boolean; active: boolean; created_at: string
}

type Envelope<T> = { success: boolean; data: T; message?: string }
export type DocumentTasks = {kb_id:string; name:string; review:number; pending:number; expiring:number}
export type ManagedFile = {
  suggestion?: DocumentSource['suggestion']
  withdrawn_on?: string
  id: string; title: string; parse_status: string; document_features?: number; document_state?: string;
  document_revision?: number; effective_from?: string; valid_through?: string; replaced_on?: string; may_review: boolean;
  details: { version?: string; number?: string; issuer?: string; previous?: string; next?: string; series?: string; comment?: string; term?: string }
}
export type DocumentPage = Paged<ManagedFile> & { policy: number; today: string }
export type DocumentSource = {
  text: string
  suggestion: { from?: string; through?: string; version?: string; issuer?: string; number?: string; long_term?: boolean; conflict?: boolean; too_large?: boolean; evidence?: string[] }
  related?: {id:string; title:string; version?:string; from?:string}[]
  events: {action:string; name:string; at:string}[]
}
const BASE = '/api/v1/bank/space'
const REG = '/api/v1/bank/registration'
const enc = encodeURIComponent
function unpack<T>(reply: Envelope<T>): T {
  if (!reply || reply.success !== true) throw new Error(reply?.message || '请求未完成，请稍后重试')
  return reply.data
}
const qs = (o: Record<string, unknown>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null && v !== '') p.set(k, String(v))
  const s = p.toString(); return s ? '?' + s : ''
}
const g = async <T>(url: string, signal?: AbortSignal) => unpack(await get<Envelope<T>>(url, { signal }))
const p = async <T>(url: string, body: object = {}) => unpack(await post<Envelope<T>>(url, body))
const pa = async <T>(url: string, body: object) => unpack(await patch<Envelope<T>>(url, body))
const pu = async <T>(url: string, body: object) => unpack(await put<Envelope<T>>(url, body))
const d = async <T = null>(url: string) => unpack(await del<Envelope<T>>(url))

const ANSWER_STREAM_KINDS: readonly AnswerStreamKind[] = [
  'progress', 'governance', 'segment', 'final', 'interrupted', 'error',
]

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function abortError() {
  if (typeof DOMException !== 'undefined') return new DOMException('The operation was aborted.', 'AbortError')
  const error = new Error('The operation was aborted.')
  error.name = 'AbortError'
  return error
}

function parseAnswerStreamEvent(raw: string, eventName: string, requestId: string): AnswerStreamEvent {
  let payload: unknown
  try {
    payload = JSON.parse(raw)
  } catch {
    throw new AnswerStreamError('回答流数据损坏，请重试。', 'error')
  }
  if (!isRecord(payload)) throw new AnswerStreamError('回答流数据格式不正确，请重试。', 'error')

  const request_id = payload.request_id
  const seq = payload.seq
  const kind = payload.kind
  const message = payload.message
  const answer = payload.answer
  if (typeof request_id !== 'string' || !request_id || request_id !== requestId) {
    throw new AnswerStreamError('回答流请求标识不一致，已停止接收。', 'error')
  }
  if (typeof seq !== 'number' || !Number.isSafeInteger(seq) || seq < 1) {
    throw new AnswerStreamError('回答流序号无效，已停止接收。', 'error')
  }
  if (typeof kind !== 'string' || !ANSWER_STREAM_KINDS.includes(kind as AnswerStreamKind)) {
    throw new AnswerStreamError('回答流事件类型无效，已停止接收。', 'error')
  }
  if (!eventName || eventName !== kind) {
    throw new AnswerStreamError('回答流事件标识不一致，已停止接收。', 'error')
  }
  if (message !== undefined && typeof message !== 'string') {
    throw new AnswerStreamError('回答流消息格式不正确，已停止接收。', 'error')
  }
  if (answer !== undefined && !isRecord(answer)) {
    throw new AnswerStreamError('回答流答案格式不正确，已停止接收。', 'error')
  }
  if ((kind === 'governance' || kind === 'segment' || kind === 'final') && answer === undefined) {
    throw new AnswerStreamError('回答流缺少必要答案，已停止接收。', 'error')
  }

  return {
    request_id,
    seq,
    kind: kind as AnswerStreamKind,
    ...(message !== undefined ? { message } : {}),
    ...(answer !== undefined ? { answer: answer as unknown as Answer } : {}),
  }
}

async function readAnswerStream(
  body: ReadableStream<Uint8Array>,
  input: AnswerStreamInput,
  options: AnswerStreamOptions,
): Promise<Answer> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let endedWithCR = false
  let wireSeq = 0
  let finalAnswer: Answer | undefined
  let terminal = false

  function readChunk(): Promise<ReadableStreamReadResult<Uint8Array>> {
    const signal = options.signal
    if (signal?.aborted) return Promise.reject(abortError())
    if (!signal) return reader.read()
    return new Promise<ReadableStreamReadResult<Uint8Array>>((resolve, reject) => {
      const onAbort = () => reject(abortError())
      signal.addEventListener('abort', onAbort, { once: true })
      reader.read().then(resolve, reject).finally(() => signal.removeEventListener('abort', onAbort))
    })
  }

  function consume(block: string) {
    if (terminal) return
    let eventName = ''
    const data: string[] = []
    for (const line of block.split('\n')) {
      if (!line || line.startsWith(':')) continue
      const colon = line.indexOf(':')
      const field = colon < 0 ? line : line.slice(0, colon)
      let value = colon < 0 ? '' : line.slice(colon + 1)
      if (value.startsWith(' ')) value = value.slice(1)
      if (field === 'event') eventName = value
      else if (field === 'data') data.push(value)
    }
    if (!data.length) return

    const event = parseAnswerStreamEvent(data.join('\n'), eventName, input.request_id)
    if (event.seq !== wireSeq + 1) {
      throw new AnswerStreamError('回答流序号不连续，请重试。', 'error')
    }
    wireSeq = event.seq
    try {
      options.onEvent?.(event)
    } catch (error) {
      const message = error && typeof error === 'object' && 'message' in error && typeof error.message === 'string'
        ? error.message.trim()
        : ''
      throw new AnswerStreamError(message || '回答流处理失败，请重试。', 'error')
    }

    if (event.kind === 'interrupted' || event.kind === 'error') {
      terminal = true
      const fallback = event.kind === 'interrupted' ? '回答生成已中断，请重试。' : '回答生成失败，请重试。'
      throw new AnswerStreamError(event.message || fallback, event.kind)
    }
    if (event.kind === 'final') {
      if (!event.answer) throw new AnswerStreamError('回答流缺少最终结果，请重试。', 'error')
      terminal = true
      finalAnswer = event.answer
    }
  }

  try {
    while (!terminal) {
      const { value, done } = await readChunk()
      const chunk = done ? decoder.decode() : value ? decoder.decode(value, { stream: true }) : ''
      if (chunk) {
        // SSE treats CRLF as one line break, even when split across reads.
        const text = endedWithCR && chunk.startsWith('\n') ? chunk.slice(1) : chunk
        endedWithCR = chunk.endsWith('\r')
        buffer += text.replace(/\r\n?/g, '\n')
      }
      let boundary = buffer.indexOf('\n\n')
      while (!terminal && boundary !== -1) {
        const block = buffer.slice(0, boundary)
        buffer = buffer.slice(boundary + 2)
        consume(block)
        boundary = buffer.indexOf('\n\n')
      }
      if (done) break
    }
    if (!terminal && buffer.trim()) consume(buffer)
    if (!terminal || !finalAnswer) {
      if (options.signal?.aborted) throw abortError()
      throw new AnswerStreamError('回答连接提前中断，请重试。', 'interrupted')
    }
    return finalAnswer
  } finally {
    try {
      await reader.cancel()
    } catch {
      // The connection may already be closed.
    }
    reader.releaseLock()
  }
}

function storageValue(key: string) {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function answerHttpMessage(payload: unknown, status: number) {
  if (isRecord(payload)) {
    if (typeof payload.message === 'string' && payload.message.trim()) return payload.message
    if (typeof payload.error === 'string' && payload.error.trim()) return payload.error
    if (isRecord(payload.error) && typeof payload.error.message === 'string' && payload.error.message.trim()) {
      return payload.error.message
    }
  }
  return `请求未完成（HTTP ${status}），请稍后重试。`
}

export async function streamAnswer(input: AnswerStreamInput, options: AnswerStreamOptions = {}): Promise<Answer> {
  const [{ getApiBaseUrl }, auth] = await Promise.all([
    import('@/utils/api-base'),
    import('@/utils/authRefresh'),
  ])
  const url = `${getApiBaseUrl()}${BASE}/answers/stream`
  const token = storageValue('weknora_token') || ''
  const tenantId = storageValue('weknora_selected_tenant_id')
  const language = storageValue('locale') || 'zh-CN'
  const requestBody: AnswerStreamInput = {
    query: input.query,
    scope: input.scope,
    request_id: input.request_id,
  }
  if (input.session_id) requestBody.session_id = input.session_id
  const body = JSON.stringify(requestBody)

  const run = async (accessToken: string) => {
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      Accept: 'text/event-stream',
      'Accept-Language': language,
      'X-Request-ID': input.request_id,
    }
    if (accessToken) headers.Authorization = `Bearer ${accessToken}`
    if (tenantId) headers['X-Tenant-ID'] = tenantId

    let response: Response
    try {
      response = await fetch(url, {
        method: 'POST',
        headers,
        body,
        signal: options.signal,
      })
    } catch {
      if (options.signal?.aborted) throw abortError()
      throw new AnswerStreamError('网络连接中断，请重试。', 'interrupted')
    }
    if (response.status === 401) throw new auth.StreamAuthError(401)
    if (!response.ok) {
      let message = ''
      try {
        message = answerHttpMessage(await response.json(), response.status)
      } catch {
        message = answerHttpMessage(undefined, response.status)
      }
      throw new AnswerStreamError(message, 'error', response.status)
    }
    if (!response.body) throw new AnswerStreamError('浏览器无法读取回答流，请重试。', 'error')
    try {
      return await readAnswerStream(response.body, input, options)
    } catch (error) {
      const name = error && typeof error === 'object' && 'name' in error ? String((error as { name?: unknown }).name) : ''
      if (options.signal?.aborted || name === 'AbortError') throw abortError()
      if (error instanceof AnswerStreamError || name === 'AnswerStreamError') throw error
      throw new AnswerStreamError('回答连接中断，请重试。', 'interrupted')
    }
  }

  const final = await auth.runStreamWithAuthRetry({
    run,
    initialToken: token,
    isEmbed: false,
    isCurrent: () => !options.signal?.aborted,
    refreshAccessToken: () => auth.refreshAccessTokenShared({
      messages: {
        pleaseRelogin: '登录已失效，请重新登录',
        tokenRefreshFailed: '登录状态刷新失败，请重新登录',
      },
    }),
    reloginMessage: '登录已失效，请重新登录',
  })
  if (!final) {
    if (options.signal?.aborted) throw abortError()
    throw new AnswerStreamError('回答请求已取消，请重试。', 'interrupted')
  }
  return final
}

export const bankSpace = {
  notices: async (kb: string, ids: string[], signal: AbortSignal, reviewOnly = false) =>
    unpack(await post<Envelope<Record<string, DocumentNotice>>>(`${BASE}/libraries/${enc(kb)}/governance/documents`, { ids, review_only: reviewOnly }, { signal })),
  mark: (kb: string, id: string, change: Pick<DocumentNotice, 'revision' | 'config_revision'> & { updated_at: string } & ({ classification: string } | { reviewed: true })) =>
    pu<unknown>(`${BASE}/libraries/${enc(kb)}/governance/documents/${enc(id)}`, change),
  printAccess: (kb: string, id: string, updated_at: string) => p<MyAccess>(`${BASE}/libraries/${enc(kb)}/governance/documents/${enc(id)}/print`, { updated_at }),
  ask: async (query: string, scope: Space | 'all', signal: AbortSignal) =>
    unpack(await post<Envelope<Answer>>(`${BASE}/answers`, { query, scope }, { signal })),
  askStream: (input: AnswerStreamInput, options?: AnswerStreamOptions) => streamAnswer(input, options),
  answerHistory: (signal?: AbortSignal) => g<Answer[]>(`${BASE}/answers`, signal),
  feedback: (id: string, value: Feedback) => p<{ value: Feedback }>(`${BASE}/answers/${enc(id)}/feedback`, { value }),
  documentTasks: (signal?: AbortSignal) => g<DocumentTasks[]>(`${BASE}/document-tasks`, signal),
  me: (signal?: AbortSignal) => g<Me>(`${BASE}/me`, signal),
  overview: (signal?: AbortSignal) => g<Overview>(`${BASE}/libraries/overview`, signal),
  libraries: (q: LibraryQuery, signal?: AbortSignal) => g<Paged<LibrarySummary>>(`${BASE}/libraries${qs(q)}`, signal),
  createDepartmentLibrary: (body: { name: string; description?: string; department_id?: string; document_policy?: number }) => p<{ kb_id: string }>(`${BASE}/libraries/department`, body),
  changePolicy: (kb: string, body: { policy: number; expected: number; scan: boolean }) => pu<{ queued: number }>(`${BASE}/libraries/${enc(kb)}/documents/policy`, body),
  documents: (kb: string, params: Record<string, unknown>, signal?: AbortSignal) => g<DocumentPage>(`${BASE}/libraries/${enc(kb)}/documents${qs(params)}`, signal),
  inspect: (kb: string, id: string, signal?: AbortSignal) => g<DocumentSource>(`${BASE}/libraries/${enc(kb)}/documents/${enc(id)}`, signal),
  documentAction: (kb: string, id: string, body: object) => p<null>(`${BASE}/libraries/${enc(kb)}/documents/${enc(id)}`, body),
  myAccess: (kb: string, signal?: AbortSignal) => g<MyAccess>(`${BASE}/libraries/${enc(kb)}/my-access`, signal),
  access: (kb: string, signal?: AbortSignal) => g<LibraryAccess>(`${BASE}/libraries/${enc(kb)}/access`, signal),
  addGrant: (kb: string, body: GrantInput) => p<Grant>(`${BASE}/libraries/${enc(kb)}/grants`, body),
  updateGrant: (kb: string, id: string, body: Partial<Pick<Grant, 'level' | 'watermark' | 'reshare'>>) => pa<Grant>(`${BASE}/libraries/${enc(kb)}/grants/${enc(id)}`, body),
  removeGrant: (kb: string, id: string) => d(`${BASE}/libraries/${enc(kb)}/grants/${enc(id)}`),
  plazaDocuments: (kb: string, signal?: AbortSignal) => g<PlazaDocument[]>(`${BASE}/libraries/${enc(kb)}/plaza-documents`, signal),
  requestShare: (kb: string, body: ShareRequestInput) => p<ShareRequest>(`${BASE}/libraries/${enc(kb)}/share-requests`, body),
  withdrawRequest: (id: string) => p<ShareRequest>(`${BASE}/share-requests/${enc(id)}/withdraw`),
  directoryUsers: (q: string, signal?: AbortSignal) => g<DirectoryUser[]>(`${BASE}/directory/users${qs({ q, limit: 20 })}`, signal),
  directoryDepartments: (signal?: AbortSignal) => g<DirectoryDepartment[]>(`${BASE}/directory/departments`, signal),
  groups: (signal?: AbortSignal) => g<GroupSummary[]>(`${BASE}/groups`, signal),
  group: (id: string, signal?: AbortSignal) => g<GroupDetail>(`${BASE}/groups/${enc(id)}`, signal),
  createGroup: (name: string) => p<GroupSummary>(`${BASE}/groups`, { name }),
  renameGroup: (id: string, name: string) => pa<GroupSummary>(`${BASE}/groups/${enc(id)}`, { name }),
  deleteGroup: (id: string) => d(`${BASE}/groups/${enc(id)}`),
  addGroupMember: (id: string, user_id: string, role: 'maintainer' | 'member') => p<GroupDetail>(`${BASE}/groups/${enc(id)}/members`, { user_id, role }),
  setGroupMemberRole: (id: string, user_id: string, role: 'maintainer' | 'member') => pa(`${BASE}/groups/${enc(id)}/members/${enc(user_id)}`, { role }),
  removeGroupMember: (id: string, user_id: string) => d(`${BASE}/groups/${enc(id)}/members/${enc(user_id)}`),
  approvals: (q: { box: ApprovalBox; kind?: ApprovalKind; q?: string }, signal?: AbortSignal) => g<ApprovalList>(`${BASE}/approvals${qs(q)}`, signal),
  approval: (kind: ApprovalKind, id: string, signal?: AbortSignal) => g<ApprovalDetail>(`${BASE}/approvals/${kind}/${enc(id)}`, signal),
  approve: (kind: ApprovalKind, id: string, body: ApproveInput) => p<ApprovalDetail>(`${BASE}/approvals/${kind}/${enc(id)}/approve`, body),
  reject: (kind: ApprovalKind, id: string, comment: string) => p<ApprovalDetail>(`${BASE}/approvals/${kind}/${enc(id)}/reject`, { comment }),
  admin: {
    settings: (signal?: AbortSignal) => g<BankSettings>(`${BASE}/admin/settings`, signal),
    saveSettings: (body: BankSettings) => pu<BankSettings>(`${BASE}/admin/settings`, body),
    departments: (signal?: AbortSignal) => g<AdminDepartment[]>(`${BASE}/admin/departments`, signal),
    addDepartment: (name: string) => p<AdminDepartment>(`${BASE}/admin/departments`, { name }),
    updateDepartment: (id: string, body: { name?: string; enabled?: boolean }) => pa<AdminDepartment>(`${BASE}/admin/departments/${enc(id)}`, body),
    setDepartmentAdmins: (id: string, user_ids: string[]) => pu<AdminDepartment>(`${BASE}/admin/departments/${enc(id)}/admins`, { user_ids }),
    members: (q: { q?: string; department_id?: string; roles?: MemberRole[]; status?: MemberStatus; page?: number; page_size?: number }, signal?: AbortSignal) =>
      g<Paged<AdminMember>>(`${BASE}/admin/members${qs({ ...q, roles: q.roles?.join(',') })}`, signal),
    updateMember: (user_id: string, body: { department_id?: string; active?: boolean }) => pa<AdminMember>(`${BASE}/admin/members/${enc(user_id)}`, body),
  },
}

export const bankRegistration = {
  options: () => g<RegistrationOptions>(`${REG}/options`),
  application: (id: string) => g<ApplicationStatus>(`${REG}/applications/${enc(id)}`),
}

// One cached identity for the shell, badges and role-dependent views.
const meState = ref<Me | null>(null)
let meLoading: Promise<Me | null> | null = null
export function useBankMe() {
  async function refresh(): Promise<Me | null> {
    meLoading = bankSpace.me().then(v => (meState.value = v)).catch(() => meState.value).finally(() => { meLoading = null })
    return meLoading
  }
  function ensure() { return meState.value ? Promise.resolve(meState.value) : (meLoading ?? refresh()) }
  function clear() { meState.value = null }
  return { me: meState, refresh, ensure, clear }
}
