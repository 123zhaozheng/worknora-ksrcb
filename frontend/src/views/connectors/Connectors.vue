<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import AppIconButton from '@/components/AppIconButton.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusBadge from '@/components/bank/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import { useConnectionDisplay } from './connectionDisplay'
import {
  createConnection, listConnectorLibraries, listConnections, revokeConnection,
  type Connection, type ConnectorLibrary, type CreateConnectionV2Request, type PersonalTool,
} from '@/api/personalConnector'
import {
  availableV2ModeOptions, canUseV2Action, capabilities, capabilitiesOf, defaultCapabilities,
  defaultV2Grant, describeConnectionGrant, describeV2Grant, isReadOnlyLibrary, isV2Library,
  isWritableLibrary, isValidV2Grant, normalizeV2Grant, readOnlyLabel, rerankAllowedV2, rerankHintV2,
  resolveV2Grant, toolsFor, v2PrimaryActionOptions, v2SearchActionOption, v2WriteActionOptions,
  type CapabilityKey, type LibraryKind, type V2Action, type V2GrantSelection, type V2GrantState,
  type V2Mode,
} from './capabilities'

// 连接器：唯一的 MCP 入口。员工和管理员同一套规则——只能把自己当前可见、且允许
// 对外提供的知识库开放给外部应用；一个连接一个地址和令牌，覆盖所选的多个库。
const auth = useAuthStore()
const usable = computed(() => auth.hasRole('viewer') && !!auth.currentUserId && !!auth.effectiveTenantId)

const libraries = ref<ConnectorLibrary[]>([])
const connections = ref<Connection[]>([])
const loading = ref(false), error = ref(''), libraryError = ref(false)
const nameInput = ref<{ focus: () => void }>()
// Same limit as internal/bankconnector/connections.go.
const libraryLimit = 50

type Dialog = 'none' | 'new' | 'issued' | 'revoke'
const dialog = ref<Dialog>('none')
const app = ref(''), picked = ref<string[]>([]), caps = ref<CapabilityKey[]>([...defaultCapabilities])
const working = ref(false), problem = ref(''), copied = ref('')
const issued = ref<{ url: string; token: string; name: string } | null>(null)
const showToken = ref(false)
const target = ref<Connection | null>(null)
const libraryGrants = reactive<Record<string, V2GrantState>>({})

const v2Libraries = computed(() => libraries.value.filter(isV2Library))
const v2Ready = computed(() => v2Libraries.value.length > 0)
const selectableLibraries = computed(() => (v2Ready.value ? v2Libraries.value : libraries.value))
const excludedLegacyCount = computed(() => (v2Ready.value ? libraries.value.length - v2Libraries.value.length : 0))
const allIds = computed(() => selectableLibraries.value.map((l) => l.kb_id))
const withinLimit = computed(() => allIds.value.length <= libraryLimit)
const allPicked = computed(() => allIds.value.length > 0 && allIds.value.every((id) => picked.value.includes(id)))
const pickedKinds = computed<LibraryKind[]>(() => {
  const kinds = new Set<LibraryKind>()
  for (const l of libraries.value) if (picked.value.includes(l.kb_id)) kinds.add(l.kind)
  return [...kinds]
})
const writable = (lib: ConnectorLibrary) => isWritableLibrary(lib)
const libraryTitle = (lib: ConnectorLibrary) => lib.title || '未命名知识库'
const libraryName = (lib: ConnectorLibrary) => libraryTitle(lib) + (lib.read_only ? '（已共享，只读）' : '')
const canDraft = computed(() => libraries.value.some(lib => picked.value.includes(lib.kb_id) && writable(lib)))
const libraryOptions = computed(() => {
  const group = (kind: LibraryKind, label: string) => {
    const children = selectableLibraries.value.filter((l) => l.kind === kind).map((l) => ({ label: libraryName(l), value: l.kb_id }))
    return children.length ? [{ group: label, children }] : []
  }
  return [...group('personal', '个人知识库'), ...group('published', '共享知识库（只读）')]
})
// Draft capabilities only make sense for personal libraries.
const offeredCaps = computed(() => capabilities.filter((c) => c.read || canDraft.value))
const tools = computed(() => toolsFor(caps.value.filter((k) => offeredCaps.value.some((c) => c.key === k)), pickedKinds.value) as PersonalTool[])
const nameOk = computed(() => app.value.trim().length > 0 && Array.from(app.value.trim()).length <= 40)
const readOk = computed(() => caps.value.some((k) => capabilities.find((c) => c.key === k)?.read))
const pickedLibraries = computed(() => {
  if (!v2Ready.value) return []
  const byId = new Map(v2Libraries.value.map((lib) => [lib.kb_id, lib]))
  const seen = new Set<string>()
  const out: ConnectorLibrary[] = []
  for (const id of picked.value) {
    const lib = byId.get(id)
    if (!lib || seen.has(id)) continue
    seen.add(id)
    out.push(lib)
  }
  return out
})
const v2PickedValid = computed(() => {
  if (picked.value.length === 0 || picked.value.length > libraryLimit) return false
  if (new Set(picked.value).size !== picked.value.length) return false
  const marked = new Set(v2Libraries.value.map((lib) => lib.kb_id))
  return picked.value.every((id) => marked.has(id))
})
const v2Selections = computed<V2GrantSelection[]>(() =>
  pickedLibraries.value.map((lib) => resolveV2Grant(lib, libraryGrants[lib.kb_id])),
)
const v2Payload = computed<CreateConnectionV2Request>(() => ({
  schema_version: 2,
  app_name: app.value.trim(),
  libraries: v2Selections.value.map(({ kb_id, actions, modes, allow_rerank }) => ({
    kb_id, actions: [...actions], modes: [...modes], allow_rerank,
  })),
}))
const v2Valid = computed(() => v2Selections.value.length > 0 && v2Selections.value.every(isValidV2Grant))
const legacyCanSave = computed(() => dialog.value === 'new' && usable.value && nameOk.value && picked.value.length > 0 && picked.value.length <= libraryLimit && readOk.value && tools.value.length > 0 && !working.value)
const v2CanSave = computed(() => dialog.value === 'new' && usable.value && nameOk.value && v2PickedValid.value && v2Valid.value && !working.value)
const canSave = computed(() => (v2Ready.value ? v2CanSave.value : legacyCanSave.value))
const footerWarning = computed(() => {
  if (!v2Ready.value) return readOk.value ? '' : '请至少选择一项读取权限'
  if (picked.value.length === 0) return ''
  if (!v2PickedValid.value) return `仅已开放新版逐库授权的知识库可用于本次创建，最多 ${libraryLimit} 个`
  if (v2Selections.value.some((item) => item.actions.length === 0)) return '每个已选知识库至少保留一项权限'
  if (v2Selections.value.some((item) => item.actions.includes('search_knowledge') && item.modes.length === 0)) return '已勾选检索的知识库请至少选择一种检索模式'
  return ''
})

let epoch = 0
async function refresh() {
  const gen = ++epoch
  loading.value = true; error.value = ''; libraryError.value = false
  if (!usable.value) { libraries.value = []; connections.value = []; loading.value = false; return }
  const [c, l] = await Promise.allSettled([listConnections(), listConnectorLibraries()])
  if (gen !== epoch) return
  connections.value = c.status === 'fulfilled' ? c.value : []
  libraries.value = l.status === 'fulfilled' ? l.value : []
  if (c.status !== 'fulfilled') error.value = '未能读取连接列表。'
  libraryError.value = l.status !== 'fulfilled'
  loading.value = false
}
function forget() {
  dialog.value = 'none'; working.value = false; problem.value = ''; copied.value = ''; showToken.value = false
  issued.value = null; target.value = null
}
function open() {
  forget()
  app.value = ''; picked.value = []; caps.value = [...defaultCapabilities]
  resetLibraryGrants()
  dialog.value = 'new'
}
function togglePickAll() { picked.value = !withinLimit.value || allPicked.value ? [] : [...allIds.value] }
async function issue() {
  if (!canSave.value) return
  const gen = epoch
  working.value = true; problem.value = ''
  try {
    const r = v2Ready.value
      ? await createConnection(v2Payload.value)
      : await createConnection(app.value.trim(), [...picked.value], [...tools.value])
    if (gen !== epoch) return
    const created = v2Ready.value && !isV2Library(r.connection) ? { ...r.connection, schema_version: 2 as const } : r.connection
    issued.value = { url: new URL(r.path, window.location.origin).href, token: r.token, name: r.connection.app_name }
    dialog.value = 'issued'
    connections.value = [created, ...connections.value.filter((x) => x.id !== created.id)]
  } catch {
    if (gen === epoch) problem.value = '创建未确认。请先刷新列表核对，再决定是否重试。'
  } finally {
    if (gen === epoch) working.value = false
  }
}
function grantOf(lib: ConnectorLibrary): V2GrantState {
  return libraryGrants[lib.kb_id] ?? defaultV2Grant(lib)
}
function effectiveGrantOf(lib: ConnectorLibrary): V2GrantState {
  return normalizeV2Grant(lib, grantOf(lib))
}
function ensureGrant(lib: ConnectorLibrary): V2GrantState {
  let grant = libraryGrants[lib.kb_id]
  if (!grant) {
    grant = defaultV2Grant(lib)
    libraryGrants[lib.kb_id] = grant
  }
  return grant
}
function syncLibraryGrants() {
  const active = new Set<string>()
  for (const lib of libraries.value) {
    if (!isV2Library(lib)) continue
    active.add(lib.kb_id)
    const existing = libraryGrants[lib.kb_id]
    libraryGrants[lib.kb_id] = existing ? normalizeV2Grant(lib, existing) : defaultV2Grant(lib)
  }
  for (const key of Object.keys(libraryGrants)) {
    if (!active.has(key)) delete libraryGrants[key]
  }
}
function resetLibraryGrants() {
  for (const key of Object.keys(libraryGrants)) delete libraryGrants[key]
  syncLibraryGrants()
}
function setV2Action(lib: ConnectorLibrary, action: V2Action, checked: boolean) {
  const grant = ensureGrant(lib)
  const nextActions = checked ? [...grant.actions, action] : grant.actions.filter((item) => item !== action)
  const normalized = normalizeV2Grant(lib, { ...grant, actions: nextActions })
  grant.actions = normalized.actions
  grant.modes = normalized.modes
  grant.allow_rerank = normalized.allow_rerank
}
function setV2Mode(lib: ConnectorLibrary, mode: V2Mode, checked: boolean) {
  const grant = ensureGrant(lib)
  const nextModes = checked ? [...grant.modes, mode] : grant.modes.filter((item) => item !== mode)
  const normalized = normalizeV2Grant(lib, { ...grant, modes: nextModes })
  grant.actions = normalized.actions
  grant.modes = normalized.modes
  grant.allow_rerank = normalized.allow_rerank
}
function setV2Rerank(lib: ConnectorLibrary, checked: boolean) {
  const grant = ensureGrant(lib)
  const normalized = normalizeV2Grant(lib, { ...grant, allow_rerank: checked })
  grant.allow_rerank = normalized.allow_rerank
}
function checkedFromEvent(event: Event): boolean {
  return !!(event.target as HTMLInputElement | null)?.checked
}
function onActionChange(lib: ConnectorLibrary, action: V2Action, event: Event) {
  setV2Action(lib, action, checkedFromEvent(event))
}
function onModeChange(lib: ConnectorLibrary, mode: V2Mode, event: Event) {
  setV2Mode(lib, mode, checkedFromEvent(event))
}
function onRerankChange(lib: ConnectorLibrary, event: Event) {
  setV2Rerank(lib, checkedFromEvent(event))
}
function availableModesOf(lib: ConnectorLibrary) {
  return availableV2ModeOptions(lib)
}
function canUseAction(lib: ConnectorLibrary, action: V2Action): boolean {
  return canUseV2Action(lib, action)
}
function actionChecked(lib: ConnectorLibrary, action: V2Action): boolean {
  return effectiveGrantOf(lib).actions.includes(action)
}
function modeChecked(lib: ConnectorLibrary, mode: V2Mode): boolean {
  return effectiveGrantOf(lib).modes.includes(mode)
}
function searchSelected(lib: ConnectorLibrary): boolean {
  return effectiveGrantOf(lib).actions.includes('search_knowledge')
}
function rerankChecked(lib: ConnectorLibrary): boolean {
  return effectiveGrantOf(lib).allow_rerank
}
function rerankSelectable(lib: ConnectorLibrary): boolean {
  return rerankAllowedV2(lib, grantOf(lib))
}
function rerankHint(lib: ConnectorLibrary): string {
  return rerankHintV2(lib, grantOf(lib))
}
function libraryStatusText(lib: ConnectorLibrary): string {
  if (lib.kind === 'published') return '共享资料 · 只读'
  if (lib.read_only) return '已共享 · 只读'
  return '未共享自有库'
}
function readOnlyReason(lib: ConnectorLibrary): string {
  if (lib.kind === 'published') return '外部共享资料只读，可授权浏览、阅读或单独的检索权限，不提供写入。'
  if (lib.read_only) return '该个人库已共享，自动转为只读，不提供写入权限。'
  return ''
}
function minimalGrantOnly(lib: ConnectorLibrary): boolean {
  return !Array.isArray(lib.allowed_actions)
}
function pickedLibraryName(kbId: string): string {
  const lib = libraries.value.find((item) => item.kb_id === kbId)
  return lib ? libraryName(lib) : kbId
}
function grantSummary(selection: V2GrantSelection): string {
  return describeV2Grant(selection)
}
function askRevoke(c: Connection) { forget(); target.value = c; dialog.value = 'revoke' }
async function confirmRevoke() {
  const c = target.value
  if (!c || working.value) return
  const gen = epoch
  working.value = true; problem.value = ''
  try {
    await revokeConnection(c.id)
    if (gen !== epoch) return
    forget(); await refresh()
  } catch {
    if (gen === epoch) problem.value = '撤销未确认，请刷新列表核对。'
  } finally {
    if (gen === epoch) working.value = false
  }
}
function configuration(token: string) {
  if (!issued.value) return ''
  return JSON.stringify({
    mcpServers: { kunxiaozhi: { type: 'streamable-http', url: issued.value.url, headers: { Authorization: 'Bearer ' + token } } },
  }, null, 2)
}
const displayToken = computed(() => showToken.value ? issued.value?.token ?? '' : '••••••••••••')
async function copy(value: string, caption: string) {
  try { await navigator.clipboard.writeText(value); copied.value = caption + '已复制' } catch { copied.value = '无法复制，请手动选中后复制' }
}

const { sections: connectionSections } = useConnectionDisplay(connections)
const day = (s: string) => new Date(s).toLocaleDateString('zh-CN')
function scopeText(c: Connection) {
  const names = (c.libraries ?? []).map(libraryName)
  if (!names.length) return '无知识库'
  return names.length <= 2 ? names.join('、') : names.slice(0, 2).join('、') + ` 等 ${names.length} 个知识库`
}
function scopeTitle(c: Connection) {
  return (c.libraries ?? []).map(libraryName).join('、')
}
function isV2Connection(c: Connection): boolean {
  return isV2Library(c)
}
function legacyConnectionCaps(c: Connection) {
  return capabilitiesOf(c.tools ?? []).filter((item) => item.read || (c.libraries ?? []).some(writable))
}
function legacySummary(c: Connection) {
  return legacyConnectionCaps(c).map(cap => cap.key === 'browse' ? '浏览' : cap.label).join('、') || '—'
}
function connectionLibraryRows(c: Connection) {
  return (c.libraries ?? []).map((lib) => ({
    lib,
    title: libraryTitle(lib),
    readOnly: isReadOnlyLibrary(lib),
    readOnlyLabel: readOnlyLabel(lib),
    view: describeConnectionGrant(lib),
  }))
}

watch(canDraft, allowed => {
  if (!allowed) caps.value = caps.value.filter(key => capabilities.some(cap => cap.key === key && cap.read))
}, { flush: 'sync' })
watch(libraries, syncLibraryGrants, { immediate: true, flush: 'sync' })
watch([() => auth.currentUserId, () => auth.effectiveTenantId, usable], () => { forget(); void refresh() }, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { ++epoch; forget() })
</script>

<template>
  <main class="connectors" aria-labelledby="connectors-title">
    <div class="connectors__body">
      <header class="cx-head">
        <h1 id="connectors-title">连接器</h1>
        <button v-if="usable && connections.length" data-testid="connection-new" type="button" class="cx-primary" :disabled="loading || !libraries.length" @click="open">
          <KxzIcon name="add" size="16px" aria-hidden="true" />新建连接
        </button>
      </header>

      <section class="cx-section" aria-label="我的连接">
        <p v-if="libraryError && !error" class="cx-status cx-banner" role="status">
          <KxzIcon name="error-circle" size="16px" aria-hidden="true" />
          暂时无法加载可选知识库
          <button type="button" class="cx-link" @click="refresh">重试</button>
        </p>
        <p v-if="loading" class="cx-status" role="status"><t-loading size="16px" />正在读取连接…</p>
        <p v-else-if="error" class="cx-status cx-banner" role="alert">
          <KxzIcon name="error-circle" size="16px" aria-hidden="true" />{{ error }}
          <button type="button" class="cx-link" @click="refresh">重试</button>
        </p>
        <EmptyState v-else-if="!connections.length && !libraryError" icon="connector" role="status"
          :title="libraries.length ? '连接支持 MCP 的应用' : '暂无可连接的知识库'"
          :description="libraries.length ? '授权办公助手查找和阅读指定文档，可随时撤销。' : '请先创建知识库，或向库管理员申请阅读权限。'">
          <button v-if="usable && libraries.length" type="button" data-testid="connection-new" class="cx-primary" @click="open">
            <KxzIcon name="add" size="16px" />新建连接
          </button>
          <RouterLink v-else class="cx-link" :to="{name:'spaceLibraries',params:{space:'personal'}}">查看个人知识库</RouterLink>
        </EmptyState>
        <div v-else-if="connections.length" class="cx-lists">
          <section v-for="section in connectionSections" :key="section.key" :class="{ 'is-history': section.key === 'history' }"
            :aria-labelledby="'cx-title-' + section.key">
            <h2 :id="'cx-title-' + section.key">{{ section.title }}
              <span class="cx-total">{{ section.items.length }}</span>
            </h2>
            <div class="cx-list">
              <table>
                <colgroup><col class="cx-col-app" /><col class="cx-col-scope" /><col class="cx-col-caps" /><col class="cx-col-state" /><col class="cx-col-act" /></colgroup>
                <thead>
                  <tr>
                    <th scope="col">应用</th>
                    <th scope="col">访问范围</th>
                    <th scope="col" class="cx-desktop">授权工具</th>
                    <th scope="col">状态</th>
                    <th scope="col"><span class="cx-sr">操作</span></th>
                  </tr>
                </thead>
                <tbody>
                  <template v-for="{ connection: c, inactive, status } in section.items" :key="c.id">
                    <tr class="cx-connection">
                      <th scope="row">
                        <span class="cx-copy"><span class="cx-glyph" aria-hidden="true"><KxzIcon name="app" size="16px" /></span>{{ c.app_name }}</span>
                      </th>
                      <td>
                        <span class="cx-scope" :title="scopeTitle(c)">{{ scopeText(c) }}</span>
                        <span v-if="!isV2Connection(c)" class="cx-caps cx-mobile" aria-label="授权工具">{{ legacySummary(c) }}</span>
                      </td>
                      <td class="cx-desktop">
                        <span v-if="!isV2Connection(c)" class="cx-caps">{{ legacySummary(c) }}</span>
                        <span v-else class="cx-tag">逐库授权</span>
                      </td>
                      <td class="cx-state">
                        <div class="cx-validity">
                          <StatusBadge :label="status" :tone="inactive ? 'idle' : 'ok'" />
                          <time :datetime="c.revoked_at || c.expires_at">{{ inactive ? '' : '至 ' }}{{ day(c.revoked_at || c.expires_at) }}</time>
                        </div>
                      </td>
                      <td class="cx-act">
                        <AppIconButton v-if="!inactive" class="cx-icon" icon="link-unlink" size="16px" placement="top"
                          data-testid="connection-revoke" :label="'撤销连接 · ' + c.app_name" tip="撤销连接" @click="askRevoke(c)" />
                      </td>
                    </tr>
                    <tr v-if="isV2Connection(c) && c.libraries?.length">
                      <td colspan="5" class="cx-grants">
                        <details>
                          <summary :aria-label="'逐库权限 · ' + c.app_name">查看逐库权限</summary>
                          <div class="cx-grants__body">
                          <div v-for="row in connectionLibraryRows(c)" :key="row.lib.kb_id" class="cx-grant-row">
                            <div class="cx-grant-row-head">
                              <strong>{{ row.title }}</strong>
                              <span v-if="row.readOnly" class="cx-tag cx-tag--readonly">{{ row.readOnlyLabel }}</span>
                            </div>
                            <div class="cx-grant-row-body">
                              <span class="cx-grant-label">授权</span>
                              <span v-for="(label, index) in row.view.actionLabels" :key="'action-' + index" class="cx-tag">{{ label }}</span>
                              <span v-if="!row.view.actionLabels.length" class="cx-tag cx-tag--muted">无动作</span>
                              <template v-if="row.view.actions.includes('search_knowledge') || row.view.modeLabels.length">
                                <span class="cx-grant-label">模式</span>
                                <span v-for="(label, index) in row.view.modeLabels" :key="'mode-' + index" class="cx-tag cx-tag--mode">{{ label }}</span>
                                <span v-if="!row.view.modeLabels.length" class="cx-tag cx-tag--muted">未选模式</span>
                              </template>
                              <span v-if="row.view.allowRerank" class="cx-tag cx-tag--rerank">重排（送模）</span>
                              <span v-else-if="row.view.actions.includes('search_knowledge')" class="cx-tag cx-tag--muted">未授重排</span>
                            </div>
                            <div v-if="row.view.actionsRestricted || row.view.modesRestricted || row.view.rerankRestricted" class="cx-grant-row-body">
                              <span v-if="row.view.actionsRestricted" class="cx-grant-note">
                                当前可用：{{ row.view.effectiveActionLabels.length ? row.view.effectiveActionLabels.join('、') : '无' }}
                              </span>
                              <span v-if="row.view.modesRestricted" class="cx-grant-note">
                                {{ row.view.effectiveModeLabels.length ? '当前可用模式：' + row.view.effectiveModeLabels.join('、') : '当前无可用检索模式' }}
                              </span>
                              <span v-if="row.view.rerankRestricted" class="cx-grant-note">重排当前不可用</span>
                            </div>
                          </div>
                          </div>
                        </details>
                      </td>
                    </tr>
                  </template>
                </tbody>
              </table>
            </div>
          </section>
        </div>
      </section>
    </div>

    <t-dialog attach="body" placement="center" :visible="dialog === 'new'" destroy-on-close role="dialog" aria-modal="true" aria-label="新建连接" header="新建连接"
      :width="v2Ready ? 'min(var(--app-dialog-lg), 94vw)' : 'min(var(--app-dialog-md), 94vw)'"
      :close-on-overlay-click="!working" :close-on-esc-keydown="!working" @opened="nameInput?.focus()" @close="!working && forget()">
      <form id="create-connection" class="cx-form" @submit.prevent="issue">
        <label class="cx-field">
          <span class="cx-label">应用名称</span>
          <t-input ref="nameInput" v-model="app" aria-label="应用名称" data-testid="connection-app" :maxlength="40" placeholder="输入接入 MCP 的应用名称" />
        </label>
        <div class="cx-field">
          <div class="cx-label-row">
            <span class="cx-label" id="cx-libs">授权知识库 <small aria-live="polite">已选 {{ picked.length }} 个</small></span>
            <button v-if="withinLimit || picked.length" type="button" class="cx-link" @click="togglePickAll">{{ allPicked || !withinLimit ? '清空' : '全选' }}</button>
          </div>
          <t-select v-model="picked" aria-labelledby="cx-libs" multiple filterable clearable :min-collapsed-num="2"
            :max="libraryLimit" :options="libraryOptions" placeholder="选择知识库" />
          <small>{{ withinLimit ? '不含以后新建的库' : '最多可选 ' + libraryLimit + ' 个' }}</small>
          <small v-if="v2Ready && excludedLegacyCount">另有 {{ excludedLegacyCount }} 个知识库尚未开放新版逐库授权，暂不可在新建连接中选择。</small>
        </div>
        <fieldset v-if="!v2Ready" class="cx-field">
          <legend class="cx-label">应用权限</legend>
          <label v-for="cap in offeredCaps" :key="cap.key" class="cx-check" :class="{ 'is-checked': caps.includes(cap.key) }">
            <input v-model="caps" type="checkbox" :value="cap.key" />
            <span><strong>{{ cap.label }}</strong><small>{{ cap.desc }}</small></span>
          </label>
        </fieldset>
        <fieldset v-else class="cx-field">
          <legend class="cx-label">逐库权限</legend>
          <p class="cx-hint">每个库默认只授浏览、阅读。检索和送模另选；仅未共享的自有库可授权写草稿。</p>
          <p v-if="!pickedLibraries.length" class="cx-empty-grants">请先选择知识库，再逐库确认权限范围。</p>
          <div v-else class="cx-grant-list">
            <section v-for="lib in pickedLibraries" :key="lib.kb_id" class="cx-grant-card" :aria-label="'授权范围：' + libraryTitle(lib)">
              <header class="cx-grant-head">
                <strong>{{ libraryTitle(lib) }}</strong>
                <span class="cx-tag" :class="{ 'cx-tag--readonly': isReadOnlyLibrary(lib) }">{{ libraryStatusText(lib) }}</span>
              </header>
              <p v-if="isReadOnlyLibrary(lib)" class="cx-grant-note">{{ readOnlyReason(lib) }}</p>
              <p v-if="minimalGrantOnly(lib)" class="cx-grant-note">该库未披露可用动作清单，仅按最小范围开放浏览与阅读授权。</p>

              <div class="cx-grant-group">
                <span class="cx-sublabel">浏览与阅读</span>
                <div class="cx-grant-options">
                  <label v-for="item in v2PrimaryActionOptions" :key="item.key" class="cx-mini-check"
                    :class="{ 'is-disabled': !canUseAction(lib, item.key), 'is-checked': actionChecked(lib, item.key) }">
                    <input type="checkbox" :checked="actionChecked(lib, item.key)" :disabled="!canUseAction(lib, item.key)"
                      @change="onActionChange(lib, item.key, $event)" />
                    <span><strong>{{ item.label }}</strong><small>{{ item.desc }}</small></span>
                  </label>
                </div>
              </div>

              <div class="cx-grant-group cx-grant-group--search">
                <span class="cx-sublabel">检索与模式（单独授权）</span>
                <label class="cx-mini-check" :class="{ 'is-disabled': !canUseAction(lib, 'search_knowledge'), 'is-checked': actionChecked(lib, 'search_knowledge') }">
                  <input type="checkbox" :checked="actionChecked(lib, 'search_knowledge')"
                    :disabled="!canUseAction(lib, 'search_knowledge')"
                    @change="onActionChange(lib, 'search_knowledge', $event)" />
                  <span><strong>{{ v2SearchActionOption.label }}</strong><small>{{ v2SearchActionOption.desc }}</small></span>
                </label>
                <p v-if="!availableModesOf(lib).length" class="cx-grant-note">该知识库当前没有可用的检索模式，暂不能授权检索。</p>
                <p v-else-if="!canUseAction(lib, 'search_knowledge')" class="cx-grant-note">该知识库当前未开放检索授权。</p>
                <template v-else>
                  <div class="cx-mode-block" :class="{ 'is-disabled': !searchSelected(lib) }">
                    <span class="cx-sublabel">检索模式（勾选检索后可选）</span>
                    <div class="cx-mode-options">
                      <label v-for="mode in availableModesOf(lib)" :key="mode.key" class="cx-mode-check" :class="{ 'is-checked': modeChecked(lib, mode.key), 'is-disabled': !searchSelected(lib) }" :title="mode.desc">
                        <input type="checkbox" :checked="modeChecked(lib, mode.key)" :disabled="!searchSelected(lib)"
                          @change="onModeChange(lib, mode.key, $event)" />
                        <span>{{ mode.label }}</span>
                      </label>
                    </div>
                    <small class="cx-mode-hint">混合/语义模式会把查询发送给嵌入模型；仅授检索不开放正文阅读。</small>
                  </div>
                  <label class="cx-mini-check cx-rerank" :class="{ 'is-disabled': !rerankSelectable(lib), 'is-checked': rerankChecked(lib) }">
                    <input type="checkbox" :checked="rerankChecked(lib)" :disabled="!rerankSelectable(lib)"
                      @change="onRerankChange(lib, $event)" />
                    <span><strong>允许重排（送模）</strong><small>{{ rerankHint(lib) }}</small></span>
                  </label>
                </template>
              </div>

              <div v-if="writable(lib)" class="cx-grant-group cx-grant-group--write">
                <span class="cx-sublabel">写入草稿（默认关闭，可分别授权）</span>
                <div class="cx-grant-options">
                  <label v-for="item in v2WriteActionOptions" :key="item.key" class="cx-mini-check"
                    :class="{ 'is-disabled': !canUseAction(lib, item.key), 'is-checked': actionChecked(lib, item.key) }">
                    <input type="checkbox" :checked="actionChecked(lib, item.key)" :disabled="!canUseAction(lib, item.key)"
                      @change="onActionChange(lib, item.key, $event)" />
                    <span><strong>{{ item.label }}</strong><small>{{ item.desc }}</small></span>
                  </label>
                </div>
              </div>
            </section>
          </div>

          <div v-if="pickedLibraries.length" class="cx-confirm" aria-label="本次授权范围确认">
            <strong class="cx-sublabel">本次授权范围确认</strong>
            <ul class="cx-confirm-list">
              <li v-for="selection in v2Selections" :key="selection.kb_id">
                <strong>{{ pickedLibraryName(selection.kb_id) }}</strong>
                <span>{{ grantSummary(selection) }}</span>
              </li>
            </ul>
          </div>
        </fieldset>
      </form>
      <template #footer>
        <p v-if="problem" class="cx-error" role="alert">{{ problem }}</p>
        <div class="cx-submit">
          <small v-if="footerWarning" class="cx-warn" role="alert">{{ footerWarning }}</small>
          <small v-else>有效期 7 天，可随时撤销</small>
          <t-button variant="outline" :disabled="working" @click="forget">取消</t-button>
          <t-button type="submit" form="create-connection" theme="primary" :loading="working" :disabled="!canSave">创建连接</t-button>
        </div>
      </template>
    </t-dialog>

    <t-dialog attach="body" placement="center" :visible="dialog === 'issued'" destroy-on-close role="dialog" aria-modal="true" aria-label="连接已创建" header="连接已创建" width="min(var(--app-dialog-md), 94vw)" :close-on-overlay-click="false" @close="forget">
      <div v-if="issued" class="cx-form">
        <p class="cx-banner" role="status"><KxzIcon name="error-circle" size="16px" aria-hidden="true" />令牌仅显示一次，请在关闭前复制到「{{ issued.name }}」。</p>
        <div class="cx-field">
          <span class="cx-label">连接地址</span>
          <div class="cx-copyline">
            <code>{{ issued.url }}</code>
            <AppIconButton icon="file-copy" label="复制地址" placement="top" @click="copy(issued.url, '地址')" />
          </div>
        </div>
        <div class="cx-field">
          <span class="cx-label">访问令牌</span>
          <div class="cx-copyline">
            <code>{{ displayToken }}</code>
            <AppIconButton :icon="showToken ? 'browse-off' : 'browse'" :label="showToken ? '隐藏令牌' : '显示令牌'" placement="top" @click="showToken = !showToken" />
            <AppIconButton icon="file-copy" label="复制令牌" placement="top" @click="copy(issued.token, '令牌')" />
          </div>
        </div>
        <div class="cx-field">
          <div class="cx-label-row"><span class="cx-label">MCP 配置示例</span><button type="button" class="cx-link" @click="copy(configuration(issued.token), '配置')">复制配置</button></div>
          <pre class="cx-config">{{ configuration(displayToken) }}</pre>
        </div>
      </div>
      <template #footer>
        <div class="cx-submit">
          <small v-if="copied" role="status">{{ copied }}</small>
          <t-button theme="primary" @click="forget">完成</t-button>
        </div>
      </template>
    </t-dialog>

    <t-dialog attach="body" placement="center" :visible="dialog === 'revoke'" destroy-on-close role="alertdialog" aria-modal="true" aria-label="撤销连接" header="撤销连接" width="min(var(--app-dialog-sm), 94vw)" :footer="false"
      :close-on-overlay-click="!working" :close-on-esc-keydown="!working" @close="!working && forget()">
      <div v-if="target" class="cx-form">
        <p>撤销后，「{{ target.app_name }}」立即无法再访问{{ scopeText(target) }}。已经被应用读走的内容无法收回。</p>
        <p v-if="problem" class="cx-error" role="alert">{{ problem }}</p>
        <footer class="cx-actions">
          <t-button variant="outline" :disabled="working" @click="forget">取消</t-button>
          <t-button theme="danger" :loading="working" @click="confirmRevoke">撤销</t-button>
        </footer>
      </div>
    </t-dialog>
  </main>
</template>

<style scoped>
.connectors { flex:1; min-height:0; min-width:0; overflow:auto; background:var(--app-bg); color:var(--app-ink); }
.connectors__body { box-sizing:border-box; max-width:calc(1200px + 2 * var(--app-page-pad)); margin-inline:auto; padding:24px var(--app-page-pad); }
.cx-head { display:flex; align-items:center; justify-content:space-between; gap:16px; }
.cx-head h1 { margin:0; font-size:var(--app-page-title); font-weight:600; line-height:28px; }
.cx-primary { flex:none; display:inline-flex; align-items:center; gap:8px; min-height:32px; padding:0 16px;
  border:0; border-radius:var(--app-radius-sm); background:var(--app-ink); color:var(--app-surface); font:inherit; font-weight:500; cursor:pointer; }
.cx-primary:hover:not(:disabled) { background:var(--app-action-hover,var(--td-brand-color-hover)); color:var(--kxz-on-primary-hover,var(--app-surface)); }
.cx-primary:disabled { opacity:.5; cursor:not-allowed; }
.cx-section { margin-top:16px; }
.cx-section :deep(.wk-empty-state) { padding-block:48px; }
.cx-section :deep(.wk-empty-state__icon) { inline-size:var(--app-space-8); block-size:var(--app-space-8); font-size:var(--app-space-8); }
.cx-section :deep(.wk-empty-state__title) { font-size:var(--app-text-lg); }
.cx-section :deep(.wk-empty-state__desc) { max-inline-size:30em; }
.cx-section :deep(.wk-empty-state__actions a) { display:inline-flex; align-items:center; min-height:32px; color:var(--app-ink); text-decoration:underline; text-underline-offset:3px; }
.cx-lists { display:grid; gap:24px; }
.cx-lists h2 { display:flex; align-items:center; gap:8px; margin:0 0 8px; font-size:var(--app-text-lg); line-height:24px; font-weight:600; }
.cx-total { color:var(--app-ink-2); font-size:var(--app-text-sm); font-variant-numeric:tabular-nums; font-weight:500; }
.cx-list { border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-surface); }
.cx-list table { border-collapse:separate; border-spacing:0; table-layout:fixed; width:100%; text-align:left; }
.cx-col-app { width:24%; }
.cx-col-scope { width:30%; }
.cx-col-state { width:184px; }
.cx-col-act { width:52px; }
.cx-list th,.cx-list td { padding:8px 12px; min-width:0; overflow-wrap:anywhere; }
.cx-list thead { position:sticky; top:0; z-index:1; }
.cx-list thead th { background:var(--app-sidebar); color:var(--app-ink-2); font-size:var(--app-text-sm); font-weight:500; border-bottom:1px solid var(--app-line); }
.cx-connection:not(:first-child) > * { border-top:1px solid var(--app-line); }
.cx-connection > * { height:48px; box-sizing:border-box; }
.cx-connection:hover { background:var(--app-hover); }
.cx-glyph { display:grid; place-items:center; flex:none; width:28px; height:28px; border-radius:var(--app-radius-sm); background:var(--app-sidebar); color:var(--app-ink-2); }
.cx-copy { font-size:var(--app-text-base); display:flex; align-items:center; gap:8px; min-width:0; font-weight:500; }
.cx-scope { display:block; color:var(--app-ink-2); font-size:var(--app-text-sm); line-height:20px; }
.cx-caps { color:var(--app-ink-2); font-size:var(--app-text-sm); line-height:20px; }
.cx-tag { padding:2px 6px; border-radius:var(--app-radius-xs); background:var(--app-sidebar); color:var(--app-ink-2); font-size:var(--app-text-xs); line-height:18px; }
.cx-tag--readonly,.cx-tag--muted { color:var(--app-ink-2); }
.cx-state { font-size:var(--app-text-xs); font-variant-numeric:tabular-nums; }
.cx-validity { display:flex; flex-wrap:wrap; align-items:center; gap:2px 8px; line-height:18px; }
.cx-state time { color:var(--app-ink-2); white-space:nowrap; }
.cx-act { text-align:right; }
.cx-act :deep(.cx-icon) { --app-icon-button:32px; }
.cx-act :deep(.cx-icon:hover) { color:var(--app-status-danger); }
.cx-list .cx-grants { padding:0 12px 8px; }
.cx-grants summary { width:fit-content; max-width:100%; min-height:28px; padding:4px 8px; box-sizing:border-box; border-radius:var(--app-radius-sm); color:var(--app-ink-2); cursor:pointer; font-size:var(--app-text-sm); line-height:20px; }
.cx-grants summary:hover { background:var(--app-hover); }
.cx-grants__body { display:grid; gap:8px; padding:12px; border:1px solid var(--app-line); border-radius:var(--app-radius-sm); background:var(--app-bg); }
.is-history .cx-list { background:var(--app-bg); }
.is-history .cx-copy { color:var(--app-ink-2); }
.cx-sr { position:absolute; width:1px; height:1px; overflow:hidden; clip:rect(0 0 0 0); white-space:nowrap; }
.cx-mobile { display:none; }
.cx-grant-row { display:grid; gap:4px; min-width:0; }
.cx-grant-row-head, .cx-grant-row-body { display:flex; flex-wrap:wrap; align-items:center; gap:var(--app-space-1) var(--app-space-2); }
.cx-grant-row-head { font-size:var(--app-text-sm); }
.cx-grant-row-head strong { font-weight:500; overflow-wrap:anywhere; }
.cx-grant-label { color:var(--app-ink-2); font-size:var(--app-text-xs); }
.cx-grant-row .cx-grant-note { font-size:var(--app-text-xs); line-height:18px; }
.cx-status { display:flex; align-items:center; gap:var(--app-space-2); padding:var(--app-space-4) var(--app-space-1); margin:0; color:var(--app-ink-2); }
.cx-link { padding:0; border:0; background:none; color:var(--app-ink); font:inherit; font-size:var(--app-text-md); cursor:pointer; }
.cx-link:hover { text-decoration:underline; }
.connectors :is(button,summary,a):focus-visible, .cx-form :is(button, input[type="checkbox"]):focus-visible { outline:2px solid var(--app-focus-border); outline-offset:2px; }

/* 浮层表单：标签在上，字段 36px，帮助文字在下，主次按钮固定在底部右侧。 */
.cx-form { display:grid; grid-template-columns:minmax(0,1fr); overflow-wrap:anywhere; gap:var(--app-space-5); color:var(--app-ink); }
.cx-submit { display:flex; flex-wrap:wrap; justify-content:flex-end; align-items:center; gap:var(--app-space-2); }
.cx-submit small { margin-right:auto; color:var(--app-ink-2); font-size:var(--app-text-sm); }
.cx-form p { margin:0; line-height:22px; }
.cx-field { display:grid; gap:var(--app-space-2); min-width:0; margin:0; padding:0; border:0; }
.cx-label { font-weight:500; }
.cx-label small { margin-left:var(--app-space-1); font-variant-numeric:tabular-nums; font-weight:400; }
.cx-label-row { display:flex; align-items:center; justify-content:space-between; }
.cx-field small { color:var(--app-ink-3); font-size:var(--app-text-sm); line-height:18px; }
.cx-check { display:flex; align-items:flex-start; gap:var(--app-space-3); padding:var(--app-space-2) var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); cursor:pointer; }
.cx-check.is-checked { border-color:var(--app-ink-2); background:var(--app-selected); }
.cx-check input { margin-top:3px; accent-color:var(--app-ink); }
.cx-check span { display:grid; gap:2px; }
.cx-check strong { font-weight:500; }
.cx-field .cx-hint { color:var(--app-ink-2); font-size:var(--app-text-sm); line-height:20px; }
.cx-field .cx-empty-grants { padding:var(--app-space-4); border:1px dashed var(--app-line); border-radius:var(--app-radius-md); color:var(--app-ink-3); font-size:var(--app-text-sm); line-height:20px; }
.cx-field .cx-grant-note { color:var(--app-ink-2); font-size:var(--app-text-sm); line-height:18px; }
.cx-grant-list { display:grid; gap:var(--app-space-3); max-height:min(50vh, 480px); overflow:auto; padding-right:2px; }
.cx-grant-card { display:grid; gap:var(--app-space-3); padding:var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-bg); }
.cx-grant-head { display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:var(--app-space-2); }
.cx-grant-head strong { font-weight:500; overflow-wrap:anywhere; }
.cx-grant-group { display:grid; gap:var(--app-space-2); }
.cx-sublabel { color:var(--app-ink-2); font-size:var(--app-text-sm); font-weight:500; }
.cx-grant-options { display:grid; grid-template-columns:repeat(auto-fit, minmax(min(100%, 210px), 1fr)); gap:var(--app-space-2); }
.cx-mini-check { display:flex; align-items:flex-start; gap:var(--app-space-2); padding:var(--app-space-2); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-surface); cursor:pointer; }
.cx-mini-check.is-checked { border-color:var(--app-ink-2); background:var(--app-selected); }
.cx-mini-check.is-disabled { opacity:.65; cursor:not-allowed; }
.cx-mini-check input { flex:none; margin-top:3px; accent-color:var(--app-ink); }
.cx-mini-check span { display:grid; gap:2px; min-width:0; }
.cx-mini-check strong { font-weight:500; }
.cx-mini-check small { color:var(--app-ink-3); font-size:var(--app-text-xs); line-height:18px; }
.cx-mode-block { display:grid; gap:var(--app-space-2); padding:var(--app-space-2); border:1px dashed var(--app-line); border-radius:var(--app-radius-md); }
.cx-mode-block.is-disabled { opacity:.65; }
.cx-mode-options { display:flex; flex-wrap:wrap; gap:var(--app-space-2); }
.cx-mode-check { display:inline-flex; align-items:center; gap:6px; padding:4px var(--app-space-2); border:1px solid var(--app-line); border-radius:var(--app-radius-pill); background:var(--app-surface); font-size:var(--app-text-sm); cursor:pointer; }
.cx-mode-check.is-checked { border-color:var(--app-ink-2); background:var(--app-selected); }
.cx-mode-check.is-disabled { opacity:.65; cursor:not-allowed; }
.cx-mode-check input { margin:0; accent-color:var(--app-ink); }
.cx-field .cx-mode-hint { color:var(--app-ink-3); font-size:var(--app-text-xs); line-height:18px; }
.cx-confirm { display:grid; gap:var(--app-space-2); padding:var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-surface); }
.cx-confirm-list { list-style:none; display:grid; gap:var(--app-space-1); margin:0; padding:0; font-size:var(--app-text-sm); }
.cx-confirm-list li { display:flex; flex-wrap:wrap; gap:var(--app-space-1) var(--app-space-2); }
.cx-confirm-list strong { font-weight:500; }
.cx-confirm-list span { color:var(--app-ink-2); }
.cx-submit small.cx-warn { color:var(--td-warning-color); }
.cx-error { margin:0 0 var(--app-space-2); text-align:left; color:var(--td-error-color); }
.cx-actions { display:flex; justify-content:flex-end; gap:var(--app-space-2); padding-top:var(--app-space-2); }
.cx-banner { display:flex; align-items:flex-start; gap:var(--app-space-2); padding:var(--app-space-2) var(--app-space-3); border-radius:var(--app-radius-md); background:var(--app-status-pending-bg); color:var(--app-ink-2); }
.cx-banner .t-icon { flex:none; margin-top:3px; color:var(--app-status-pending); }
.cx-status.cx-banner { margin-bottom:12px; }
.cx-banner[role="alert"] { background:var(--app-status-danger-bg); }
.cx-banner[role="alert"] .t-icon { color:var(--app-status-danger); }
.cx-copyline { --app-icon-button:36px; display:flex; align-items:center; gap:var(--app-space-2); }
.cx-copyline code, .cx-config { flex:1; min-width:0; padding:var(--app-space-2) var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-bg);
  font:var(--app-text-sm)/1.6 var(--app-font-family-mono); overflow-wrap:anywhere; }
.cx-config { margin:0; max-height:180px; overflow:auto; white-space:pre; }
@media (max-width:1120px) {
  .cx-col-state { width:116px; }
}
@media (max-width:720px) {
  .connectors__body { padding:var(--app-space-4) var(--app-space-4) var(--app-space-8); }
  .cx-primary { min-height:44px; }
  .cx-col-app { width:26%; }
  .cx-col-scope { width:auto; }
  .cx-col-caps,.cx-desktop { display:none; }
  .cx-col-state { width:96px; }
  .cx-col-act { width:56px; }
  .cx-act :deep(.cx-icon) { --app-icon-button:44px; }
  .cx-grants summary, .cx-section :deep(.wk-empty-state__actions a) { min-height:44px; }
  .cx-mobile { display:flex; margin-top:4px; }
  .cx-list th,.cx-list td { padding-inline:6px; }
  .cx-glyph { display:none; }
  .cx-list .cx-grants { padding-inline:8px; }
  .cx-grant-options { grid-template-columns:minmax(0, 1fr); }
  .cx-grant-list { max-height:none; overflow:visible; padding-right:0; }
  .cx-submit small { flex-basis:100%; text-align:left; }
  .cx-copyline { --app-icon-button:40px; gap:var(--app-space-1); }
  .cx-copyline code { padding-inline:var(--app-space-2); }
  .cx-config { white-space:pre-wrap; }
}
</style>
