// 连接能力：员工按「能做什么」勾选，再按所选知识库的类型落到具体工具上。
// 纯函数，不依赖请求层，便于在组件测试中直接使用。
export type LibraryKind = 'personal' | 'published'
export type CapabilityKey = 'browse' | 'search' | 'read' | 'draft' | 'discard'
type Capability = { key: CapabilityKey; label: string; desc: string; icon: string; tools: string[]; read: boolean }

export const capabilities: readonly Capability[] = [
  { key: 'browse', label: '浏览目录', desc: '列出知识库和其中的文档', icon: 'view-list', tools: ['list_documents', 'list_published_documents'], read: true },
  { key: 'search', label: '检索', desc: '按关键词查找段落或已发布摘录', icon: 'search', tools: ['grep_chunks', 'search_published'], read: true },
  { key: 'read', label: '阅读', desc: '分页读取解析后的文字，不含原件和下载', icon: 'book-open', tools: ['read_document', 'read_published_excerpt'], read: true },
  { key: 'draft', label: '写入草稿', desc: '仅在本人未共享的个人库中新建或修改本连接的草稿，不发布', icon: 'edit', tools: ['add_document', 'update_document'], read: false },
  { key: 'discard', label: '删除草稿', desc: '仅删除本人未共享个人库中由本连接创建、未经人工改动的草稿', icon: 'delete', tools: ['delete_document'], read: false },
]
export const defaultCapabilities: CapabilityKey[] = ['browse', 'search', 'read']

const published = new Set(['list_published_documents', 'search_published', 'read_published_excerpt'])
export const kindOf = (tool: string): LibraryKind => (published.has(tool) ? 'published' : 'personal')

/** Tools for the chosen capabilities, limited to the kinds of library actually selected. */
export function toolsFor(keys: readonly string[], kinds: readonly LibraryKind[]): string[] {
  const out: string[] = []
  for (const c of capabilities) {
    if (!keys.includes(c.key)) continue
    for (const t of c.tools) if (kinds.includes(kindOf(t))) out.push(t)
  }
  return out
}

/** Capabilities a stored connection grants, for display. */
export function capabilitiesOf(tools: readonly string[]): Capability[] {
  return capabilities.filter((c) => c.tools.some((t) => tools.includes(t)))
}

// ── 新版 v2 逐库授权 ─────────────────────────────────────────────────────────
export const v2ModeKeys = ['hybrid', 'semantic', 'keyword', 'literal'] as const
export type V2Mode = (typeof v2ModeKeys)[number]
// B03 rejects rerank unless at least one authorized mode is indexed (not literal).
const rerankEligibleModes = new Set<string>(['hybrid', 'semantic', 'keyword'])
const hasRerankEligibleMode = (modes: readonly string[]): boolean => modes.some((mode) => rerankEligibleModes.has(mode))

export const v2ActionKeys = [
  'list_documents',
  'search_knowledge',
  'read_document',
  'add_document',
  'update_document',
] as const
export type V2Action = (typeof v2ActionKeys)[number]

export type V2ModeOption = { key: V2Mode; label: string; desc: string }
const v2ModeOptionMap: Record<V2Mode, V2ModeOption> = {
  hybrid: { key: 'hybrid', label: '混合', desc: '向量与关键词混合检索' },
  semantic: { key: 'semantic', label: '语义', desc: '按语义向量检索，查询会发送给嵌入模型' },
  keyword: { key: 'keyword', label: '关键词', desc: '按关键词匹配文档片段' },
  literal: { key: 'literal', label: '字面', desc: '按原文精确字面匹配' },
}
export const v2ModeOptions: readonly V2ModeOption[] = v2ModeKeys.map((key) => v2ModeOptionMap[key])

export type V2ActionOption = { key: V2Action; label: string; desc: string; write: boolean }
const v2ActionOptionMap: Record<V2Action, V2ActionOption> = {
  list_documents: { key: 'list_documents', label: '浏览', desc: '列出本库的文档标题和可用信息', write: false },
  search_knowledge: { key: 'search_knowledge', label: '检索', desc: '单独授权；按所选模式检索本库内容，仅授检索不开放正文阅读', write: false },
  read_document: { key: 'read_document', label: '阅读', desc: '阅读解析后的文档内容，不含原件和下载', write: false },
  add_document: { key: 'add_document', label: '新建草稿', desc: '仅在未共享的自有库中新建未索引的私有 Markdown 草稿，不发布', write: true },
  update_document: { key: 'update_document', label: '修改草稿', desc: '仅修改本连接创建且未经人工改动的私有草稿', write: true },
}
export const v2ActionOptions: readonly V2ActionOption[] = v2ActionKeys.map((key) => v2ActionOptionMap[key])
export const v2PrimaryActionOptions: readonly V2ActionOption[] = [
  v2ActionOptionMap.list_documents,
  v2ActionOptionMap.read_document,
]
export const v2SearchActionOption: V2ActionOption = v2ActionOptionMap.search_knowledge
export const v2WriteActionOptions: readonly V2ActionOption[] = [
  v2ActionOptionMap.add_document,
  v2ActionOptionMap.update_document,
]
export const v2DefaultActionKeys: readonly V2Action[] = ['list_documents', 'read_document']

export type V2LibraryLike = {
  kb_id?: string
  kind?: LibraryKind | string
  read_only?: boolean
  schema_version?: number
  available_modes?: readonly string[] | null
  allowed_actions?: readonly string[] | null
  rerank_available?: boolean
}

export type V2GrantState = {
  actions: V2Action[]
  modes: V2Mode[]
  allow_rerank: boolean
}

export type V2GrantSelection = V2GrantState & { kb_id: string }

export type V2GrantedLibraryLike = {
  kind?: LibraryKind | string
  read_only?: boolean
  actions?: readonly string[] | null
  modes?: readonly string[] | null
  allow_rerank?: boolean
  allowed_actions?: readonly string[] | null
  available_modes?: readonly string[] | null
  rerank_available?: boolean
}

export type V2GrantView = {
  actions: string[]
  actionLabels: string[]
  modes: string[]
  modeLabels: string[]
  allowRerank: boolean
  readOnly: boolean
  readOnlyLabel: string
  effectiveActions: string[]
  effectiveActionLabels: string[]
  effectiveModes: string[]
  effectiveModeLabels: string[]
  actionsRestricted: boolean
  modesRestricted: boolean
  rerankAvailable: boolean
  rerankRestricted: boolean
}

export function isV2Library(lib: { schema_version?: number }): boolean {
  return lib.schema_version === 2
}

export function isWritableLibrary(lib: { kind?: string; read_only?: boolean }): boolean {
  return lib.kind === 'personal' && lib.read_only !== true
}

export function isReadOnlyLibrary(lib: { kind?: string; read_only?: boolean }): boolean {
  return lib.read_only === true || lib.kind === 'published'
}

export function readOnlyLabel(lib: { kind?: string; read_only?: boolean }): string {
  if (lib.kind === 'published') return '共享资料 · 只读'
  if (lib.read_only === true) return '已共享 · 只读'
  return ''
}

export function v2ActionLabel(action: string): string {
  return Object.prototype.hasOwnProperty.call(v2ActionOptionMap, action)
    ? v2ActionOptionMap[action as V2Action].label
    : action
}

export function v2ModeLabel(mode: string): string {
  return Object.prototype.hasOwnProperty.call(v2ModeOptionMap, mode)
    ? v2ModeOptionMap[mode as V2Mode].label
    : mode
}

export function availableV2Modes(lib: { available_modes?: readonly string[] | null }): V2Mode[] {
  const source = Array.isArray(lib.available_modes) ? lib.available_modes : []
  const available = new Set(source)
  return v2ModeKeys.filter((mode) => available.has(mode))
}

export function availableV2ModeOptions(lib: { available_modes?: readonly string[] | null }): V2ModeOption[] {
  return availableV2Modes(lib).map((mode) => v2ModeOptionMap[mode])
}

export function canUseV2Action(lib: V2LibraryLike, action: V2Action): boolean {
  if ((action === 'add_document' || action === 'update_document') && !isWritableLibrary(lib)) return false
  if (action === 'search_knowledge' && availableV2Modes(lib).length === 0) return false
  if (Array.isArray(lib.allowed_actions)) return lib.allowed_actions.includes(action)
  // Missing availability fails closed to the minimal browse + read baseline.
  return action === 'list_documents' || action === 'read_document'
}

export function allowedV2Actions(lib: V2LibraryLike): V2Action[] {
  return v2ActionKeys.filter((action) => canUseV2Action(lib, action))
}

/** Initial v2 selection: browse and read only, writes/search/modes/rerank stay off. */
export function defaultV2Grant(lib: V2LibraryLike): V2GrantState {
  const allowed = new Set(allowedV2Actions(lib))
  return {
    actions: v2DefaultActionKeys.filter((action) => allowed.has(action)),
    modes: [],
    allow_rerank: false,
  }
}

/**
 * Resolve a v2 grant to the exact wire intent: drop unavailable choices, keep
 * modes empty without search, and allow rerank only with an explicit non-literal mode.
 */
export function normalizeV2Grant(lib: V2LibraryLike, grant?: Partial<V2GrantState> | null): V2GrantState {
  const allowed = new Set(allowedV2Actions(lib))
  const requestedActions = Array.isArray(grant?.actions) ? grant.actions : []
  const actions = v2ActionKeys.filter((action) => allowed.has(action) && requestedActions.includes(action))
  if (!actions.includes('search_knowledge')) {
    return { actions, modes: [], allow_rerank: false }
  }
  const available = new Set(availableV2Modes(lib))
  const requestedModes = Array.isArray(grant?.modes) ? grant.modes : []
  const modes = v2ModeKeys.filter((mode) => available.has(mode) && requestedModes.includes(mode))
  return {
    actions,
    modes,
    allow_rerank: grant?.allow_rerank === true && lib.rerank_available === true && hasRerankEligibleMode(modes),
  }
}

export function resolveV2Grant(
  lib: V2LibraryLike & { kb_id: string },
  grant?: Partial<V2GrantState> | null,
): V2GrantSelection {
  return { kb_id: lib.kb_id, ...normalizeV2Grant(lib, grant) }
}

export function isValidV2Grant(grant: Pick<V2GrantState, 'actions' | 'modes' | 'allow_rerank'>): boolean {
  if (grant.actions.length === 0) return false
  if (grant.actions.includes('search_knowledge') && grant.modes.length === 0) return false
  if (grant.allow_rerank && (!grant.actions.includes('search_knowledge') || !hasRerankEligibleMode(grant.modes))) return false
  return true
}

export function rerankAllowedV2(lib: V2LibraryLike, grant?: Partial<V2GrantState> | null): boolean {
  if (lib.rerank_available !== true) return false
  const normalized = normalizeV2Grant(lib, grant)
  return normalized.actions.includes('search_knowledge') && hasRerankEligibleMode(normalized.modes)
}

export function rerankHintV2(lib: V2LibraryLike, grant?: Partial<V2GrantState> | null): string {
  if (lib.rerank_available !== true) return '该知识库当前不具备重排送模条件。'
  const normalized = normalizeV2Grant(lib, grant)
  if (!normalized.actions.includes('search_knowledge')) return '需先勾选检索并至少选择一种模式，才可开启重排送模。'
  if (normalized.modes.length === 0) return '请至少选择一种检索模式，才可开启重排送模。'
  if (!hasRerankEligibleMode(normalized.modes)) return '仅选字面检索时不能开启重排，请同时选择混合、语义或关键词模式。'
  return '将命中的片段发送给重排模型重新排序（送模）。'
}

/** Human-readable scope before confirming a new v2 connection. */
export function describeV2Grant(grant: Pick<V2GrantState, 'actions' | 'modes' | 'allow_rerank'>): string {
  if (grant.actions.length === 0) return '未授予任何权限'
  const parts = [grant.actions.map(v2ActionLabel).join('、')]
  if (grant.actions.includes('search_knowledge')) {
    parts.push(grant.modes.length ? `模式：${grant.modes.map(v2ModeLabel).join('、')}` : '未选检索模式')
    if (grant.allow_rerank && hasRerankEligibleMode(grant.modes)) parts.push('重排（送模）')
  }
  return parts.join('；')
}

/** Stored v2 grant intent alongside optional live availability for display. */
export function describeConnectionGrant(lib: V2GrantedLibraryLike): V2GrantView {
  const actions = Array.isArray(lib.actions) ? [...lib.actions] : []
  const modes = Array.isArray(lib.modes) ? [...lib.modes] : []
  const readOnly = isReadOnlyLibrary(lib)
  let effectiveActions = actions.filter((action) => {
    const write = action === 'add_document' || action === 'update_document' || action === 'delete_document'
    return !(readOnly && write)
  })
  if (Array.isArray(lib.allowed_actions)) {
    const allowed = new Set(lib.allowed_actions)
    effectiveActions = effectiveActions.filter((action) => allowed.has(action))
  }
  const searchEffective = effectiveActions.includes('search_knowledge')
  let effectiveModes = searchEffective ? modes : []
  if (Array.isArray(lib.available_modes)) {
    const available = new Set(lib.available_modes)
    effectiveModes = effectiveModes.filter((mode) => available.has(mode))
  }
  const allowRerank = lib.allow_rerank === true
  const rerankAvailable = allowRerank && searchEffective && hasRerankEligibleMode(effectiveModes) && lib.rerank_available !== false
  const sameList = (left: string[], right: string[]) => left.length === right.length && left.every((item, index) => item === right[index])
  return {
    actions,
    actionLabels: actions.map(v2ActionLabel),
    modes,
    modeLabels: modes.map(v2ModeLabel),
    allowRerank,
    readOnly,
    readOnlyLabel: readOnlyLabel(lib),
    effectiveActions,
    effectiveActionLabels: effectiveActions.map(v2ActionLabel),
    effectiveModes,
    effectiveModeLabels: effectiveModes.map(v2ModeLabel),
    actionsRestricted: !sameList(actions, effectiveActions),
    modesRestricted: !sameList(modes, effectiveModes),
    rerankAvailable,
    rerankRestricted: allowRerank && !rerankAvailable,
  }
}
