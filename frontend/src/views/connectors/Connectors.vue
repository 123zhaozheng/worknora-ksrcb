<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import AppIconButton from '@/components/AppIconButton.vue'
import EmptyState from '@/components/EmptyState.vue'
import { useAuthStore } from '@/stores/auth'
import {
  createConnection, listConnectorLibraries, listConnections, revokeConnection,
  type Connection, type ConnectorLibrary, type PersonalTool,
} from '@/api/personalConnector'
import { capabilities, capabilitiesOf, defaultCapabilities, toolsFor, type CapabilityKey, type LibraryKind } from './capabilities'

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

const allIds = computed(() => libraries.value.map((l) => l.kb_id))
const withinLimit = computed(() => allIds.value.length <= libraryLimit)
const allPicked = computed(() => allIds.value.length > 0 && allIds.value.every((id) => picked.value.includes(id)))
const pickedKinds = computed<LibraryKind[]>(() => {
  const kinds = new Set<LibraryKind>()
  for (const l of libraries.value) if (picked.value.includes(l.kb_id)) kinds.add(l.kind)
  return [...kinds]
})
const writable = (lib: ConnectorLibrary) => lib.kind === 'personal' && !lib.read_only
const libraryName = (lib: ConnectorLibrary) => (lib.title || '未命名知识库') + (lib.read_only ? '（已共享，只读）' : '')
const canDraft = computed(() => libraries.value.some(lib => picked.value.includes(lib.kb_id) && writable(lib)))
const libraryOptions = computed(() => {
  const group = (kind: LibraryKind, label: string) => {
    const children = libraries.value.filter((l) => l.kind === kind).map((l) => ({ label: libraryName(l), value: l.kb_id }))
    return children.length ? [{ group: label, children }] : []
  }
  return [...group('personal', '个人知识库'), ...group('published', '共享知识库（只读）')]
})
// Draft capabilities only make sense for personal libraries.
const offeredCaps = computed(() => capabilities.filter((c) => c.read || canDraft.value))
const tools = computed(() => toolsFor(caps.value.filter((k) => offeredCaps.value.some((c) => c.key === k)), pickedKinds.value) as PersonalTool[])
const nameOk = computed(() => app.value.trim().length > 0 && Array.from(app.value.trim()).length <= 40)
const readOk = computed(() => caps.value.some((k) => capabilities.find((c) => c.key === k)?.read))
const canSave = computed(() => dialog.value === 'new' && usable.value && nameOk.value && picked.value.length > 0 && picked.value.length <= libraryLimit && readOk.value && tools.value.length > 0 && !working.value)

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
  dialog.value = 'new'
}
function togglePickAll() { picked.value = !withinLimit.value || allPicked.value ? [] : [...allIds.value] }
async function issue() {
  if (!canSave.value) return
  const gen = epoch
  working.value = true; problem.value = ''
  try {
    const r = await createConnection(app.value.trim(), [...picked.value], [...tools.value])
    if (gen !== epoch) return
    issued.value = { url: new URL(r.path, window.location.origin).href, token: r.token, name: r.connection.app_name }
    dialog.value = 'issued'
    connections.value = [r.connection, ...connections.value.filter((x) => x.id !== r.connection.id)]
  } catch {
    if (gen === epoch) problem.value = '创建未确认。请先刷新列表核对，再决定是否重试。'
  } finally {
    if (gen === epoch) working.value = false
  }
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

const inactive = (c: Connection) => !!c.revoked_at || new Date(c.expires_at).getTime() <= Date.now()
const day = (s: string) => new Date(s).toLocaleDateString('zh-CN')
function scopeText(c: Connection) {
  const names = c.libraries.map(libraryName)
  if (!names.length) return '无知识库'
  return names.length <= 2 ? names.join('、') : names.slice(0, 2).join('、') + ` 等 ${names.length} 个知识库`
}
function stateText(c: Connection) {
  if (c.revoked_at) return '已撤销'
  if (new Date(c.expires_at).getTime() <= Date.now()) return '已过期'
  return '到期 ' + day(c.expires_at)
}

watch(canDraft, allowed => {
  if (!allowed) caps.value = caps.value.filter(key => capabilities.some(cap => cap.key === key && cap.read))
}, { flush: 'sync' })
watch([() => auth.currentUserId, () => auth.effectiveTenantId, usable], () => { forget(); void refresh() }, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { ++epoch; forget() })
defineExpose({ open, issue, picked, caps, app, tools, offeredCaps, canSave, libraries, togglePickAll, allPicked })
</script>

<template>
  <main class="connectors" aria-labelledby="connectors-title">
    <div class="connectors__body">
      <header class="cx-head">
        <h1 id="connectors-title">连接器<span v-if="!loading && connections.length">{{ connections.length }}</span></h1>
        <button v-if="usable && connections.length" data-testid="connection-new" type="button" class="cx-primary" :disabled="loading || !libraries.length" @click="open">
          <t-icon name="add" size="16px" aria-hidden="true" />新建连接
        </button>
      </header>

      <section class="cx-section" aria-label="我的连接">
        <p v-if="libraryError && !error" class="cx-status" role="status">
          暂时无法加载可选知识库
          <button type="button" class="cx-link" @click="refresh">重试</button>
        </p>
        <p v-if="loading" class="cx-status" role="status"><t-loading size="16px" />正在读取连接…</p>
        <p v-else-if="error" class="cx-status" role="status">
          <t-icon name="error-circle" size="16px" aria-hidden="true" />{{ error }}
          <button type="button" class="cx-link" @click="refresh">重试</button>
        </p>
        <EmptyState v-else-if="!connections.length && !libraryError" icon="link" role="status"
          :title="libraries.length ? '连接支持 MCP 的应用' : '暂无可连接的知识库'"
          :description="libraries.length ? '让办公助手在你选定的知识库中查找和阅读文档，随时可以撤销连接。' : '先创建知识库或获得可阅读权限，再为办公助手配置连接。'">
          <button v-if="usable && libraries.length" type="button" data-testid="connection-new" class="cx-primary" @click="open">
            <t-icon name="add" size="16px" />新建连接
          </button>
          <RouterLink v-else class="cx-link" :to="{name:'spaceLibraries',params:{space:'personal'}}">查看个人知识库</RouterLink>
        </EmptyState>
        <ul v-else-if="connections.length" class="cx-list">
          <li v-for="c in connections" :key="c.id" :class="{ 'is-off': inactive(c) }">
            <span class="cx-glyph" aria-hidden="true"><t-icon name="app" size="18px" /></span>
            <div class="cx-copy">
              <strong>{{ c.app_name }}</strong>
              <small :title="c.libraries.map(libraryName).join('、')">{{ scopeText(c) }}</small>
            </div>
            <span class="cx-caps" aria-label="应用权限">
              <span v-for="cap in capabilitiesOf(c.tools).filter(item => item.read || c.libraries.some(writable))" :key="cap.key" class="cx-tag">{{ cap.label }}</span>
            </span>
            <span class="cx-state" :class="{ 'is-off': inactive(c) }">{{ stateText(c) }}</span>
            <AppIconButton v-if="!inactive(c)" class="cx-icon" icon="link-unlink" size="16px" placement="top"
              data-testid="connection-revoke" :label="'撤销连接 · ' + c.app_name" tip="撤销连接" @click="askRevoke(c)" />
          </li>
        </ul>
      </section>
    </div>

    <t-dialog attach="body" placement="center" :visible="dialog === 'new'" destroy-on-close header="新建连接" width="min(480px, 94vw)"
      :close-on-overlay-click="!working" :close-on-esc-keydown="!working" @opened="nameInput?.focus()" @close="!working && forget()">
      <form id="create-connection" class="cx-form" @submit.prevent="issue">
        <label class="cx-field">
          <span class="cx-label">应用名称</span>
          <t-input ref="nameInput" v-model="app" aria-label="应用名称" data-testid="connection-app" :maxlength="40" placeholder="输入接入 MCP 的应用名称" />
        </label>
        <div class="cx-field">
          <div class="cx-label-row">
            <span class="cx-label" id="cx-libs">授权知识库</span>
            <button v-if="withinLimit || picked.length" type="button" class="cx-link" @click="togglePickAll">{{ allPicked || !withinLimit ? '清空' : '全选' }}</button>
          </div>
          <t-select v-model="picked" aria-labelledby="cx-libs" multiple filterable clearable :min-collapsed-num="2"
            :max="libraryLimit" :options="libraryOptions" placeholder="选择知识库" />
          <small aria-live="polite">已选 {{ picked.length }} 个{{ withinLimit ? '，不含以后新建的库' : '，最多可选 ' + libraryLimit + ' 个' }}</small>
        </div>
        <fieldset class="cx-field">
          <legend class="cx-label">应用权限</legend>
          <label v-for="cap in offeredCaps" :key="cap.key" class="cx-check">
            <input v-model="caps" type="checkbox" :value="cap.key" />
            <span><strong>{{ cap.label }}</strong><small>{{ cap.desc }}</small></span>
          </label>
        </fieldset>
      </form>
      <template #footer>
        <p v-if="problem" class="cx-error" role="alert">{{ problem }}</p>
        <div class="cx-submit">
          <small v-if="!readOk" class="cx-warn" role="alert">请至少选择一项读取权限</small>
          <small v-else>有效期 7 天，可随时撤销</small>
          <t-button variant="outline" :disabled="working" @click="forget">取消</t-button>
          <t-button type="submit" form="create-connection" theme="primary" :loading="working" :disabled="!canSave">创建连接</t-button>
        </div>
      </template>
    </t-dialog>

    <t-dialog attach="body" placement="center" :visible="dialog === 'issued'" destroy-on-close header="连接已创建" width="min(560px, 94vw)" :close-on-overlay-click="false" @close="forget">
      <div v-if="issued" class="cx-form">
        <p class="cx-banner" role="status"><t-icon name="error-circle" size="16px" aria-hidden="true" />令牌仅显示一次，请在关闭前复制到「{{ issued.name }}」。</p>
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

    <t-dialog attach="body" placement="center" :visible="dialog === 'revoke'" destroy-on-close header="撤销连接" width="min(420px, 94vw)" :footer="false"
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
.connectors__body { box-sizing:border-box; max-width:calc(1200px + 2 * var(--app-page-pad)); margin-inline:auto; padding:var(--app-space-8) var(--app-page-pad) var(--app-space-10); }
.cx-head { display:flex; align-items:center; justify-content:space-between; gap:var(--app-space-4); }
.cx-head h1 { display:flex; align-items:baseline; gap:var(--app-space-2); margin:0; font-size:var(--app-page-title); font-weight:600; line-height:1.3; }
.cx-head h1 span { color:var(--app-ink-3); font-size:var(--app-text-lg); font-weight:400; font-variant-numeric:tabular-nums; }
.cx-primary { flex:none; display:inline-flex; align-items:center; gap:var(--app-space-2); min-height:var(--app-control-h); padding:0 var(--app-space-4);
  border:0; border-radius:var(--app-radius-md); background:var(--app-ink); color:var(--app-surface); font:inherit; font-weight:500; cursor:pointer; }
.cx-primary:hover:not(:disabled) { background:var(--td-brand-color-hover); }
.cx-primary:disabled { opacity:.5; cursor:not-allowed; }
.cx-section { margin-top:var(--app-space-5); }
.cx-section :deep(.wk-empty-state) { min-height:220px;background:var(--app-surface);border:1px solid var(--app-line);border-radius:var(--app-radius-lg) }
.cx-list { list-style:none; margin:0; padding:0; border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-surface); overflow:hidden; }
.cx-list li { display:flex; align-items:center; gap:var(--app-space-3); min-height:60px; padding:var(--app-space-2) var(--app-space-3) var(--app-space-2) var(--app-space-4);
  border-bottom:1px solid var(--app-line); transition:background-color var(--app-motion-fast) ease; }
.cx-list li:last-child { border-bottom:0; }
.cx-list li:hover { background:var(--app-hover); }
.cx-list li.is-off { color:var(--app-ink-3); }
.cx-glyph { display:grid; place-items:center; flex:none; width:32px; height:32px; border-radius:var(--app-radius-md); background:var(--app-selected); color:var(--app-on-selected); }
.is-off .cx-glyph { background:var(--app-sidebar); color:var(--app-ink-3); }
.cx-copy { display:grid; gap:2px; flex:1; min-width:0; }
.cx-copy strong { font-weight:500; overflow-wrap:anywhere; }
.cx-copy small { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:var(--app-text-sm); color:var(--app-ink-3); }
.cx-caps { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:var(--app-space-1); max-width:40%; }
.cx-tag { padding:1px var(--app-space-2); border-radius:var(--app-radius-pill); background:var(--app-sidebar); color:var(--app-ink-2); font-size:var(--app-text-xs); white-space:nowrap; }
.cx-state { flex:none; min-width:7.5em; text-align:right; font-size:var(--app-text-sm); color:var(--app-ink-2); font-variant-numeric:tabular-nums; }
.cx-state.is-off { color:var(--app-ink-3); }
.cx-list :deep(.cx-icon) { --app-icon-button:34px; flex:none; }
.cx-list :deep(.cx-icon:hover) { color:var(--td-error-color); }
.cx-status { display:flex; align-items:center; gap:var(--app-space-2); padding:var(--app-space-4) var(--app-space-1); margin:0; color:var(--app-ink-2); }
.cx-link { padding:0; border:0; background:none; color:var(--app-on-selected); font:inherit; font-size:var(--app-text-md); cursor:pointer; }
.cx-link:hover { text-decoration:underline; }
.connectors button:focus-visible, .cx-form :is(button, input[type="checkbox"]):focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }

/* 浮层表单：标签在上，字段 36px，帮助文字在下，主次按钮固定在底部右侧。 */
.cx-form { display:grid; grid-template-columns:minmax(0,1fr); overflow-wrap:anywhere; gap:var(--app-space-5); color:var(--app-ink); }
.cx-submit { display:flex; flex-wrap:wrap; justify-content:flex-end; align-items:center; gap:var(--app-space-2); }
.cx-submit small { margin-right:auto; color:var(--app-ink-2); font-size:var(--app-text-sm); }
.cx-form p { margin:0; line-height:22px; }
.cx-field { display:grid; gap:var(--app-space-2); min-width:0; margin:0; padding:0; border:0; }
.cx-label { font-weight:500; }
.cx-label-row { display:flex; align-items:center; justify-content:space-between; }
.cx-field small { color:var(--app-ink-3); font-size:var(--app-text-sm); line-height:18px; }
.cx-check { display:flex; align-items:flex-start; gap:var(--app-space-3); padding:var(--app-space-2) var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); cursor:pointer; }
.cx-check:has(input:checked) { border-color:color-mix(in srgb, var(--td-brand-color) 45%, var(--app-line)); background:var(--app-selected); }
.cx-check input { margin-top:3px; accent-color:var(--td-brand-color); }
.cx-check span { display:grid; gap:2px; }
.cx-check strong { font-weight:500; }
.cx-submit small.cx-warn { color:var(--td-warning-color); }
.cx-error { margin:0 0 var(--app-space-2); text-align:left; color:var(--td-error-color); }
.cx-actions { display:flex; justify-content:flex-end; gap:var(--app-space-2); padding-top:var(--app-space-2); }
.cx-banner { display:flex; align-items:flex-start; gap:var(--app-space-2); padding:var(--app-space-2) var(--app-space-3); border-radius:var(--app-radius-md); background:color-mix(in srgb, var(--td-warning-color) 12%, transparent); color:var(--app-ink); }
.cx-banner .t-icon { flex:none; margin-top:3px; color:var(--td-warning-color); }
.cx-copyline { --app-icon-button:36px; display:flex; align-items:center; gap:var(--app-space-2); }
.cx-copyline code, .cx-config { flex:1; min-width:0; padding:var(--app-space-2) var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-bg);
  font:var(--app-text-sm)/1.6 var(--app-font-family-mono); overflow-wrap:anywhere; }
.cx-config { margin:0; max-height:180px; overflow:auto; white-space:pre; }
@media (max-width:720px) {
  .connectors__body { padding:var(--app-space-4) var(--app-space-4) var(--app-space-8); }
  .cx-primary { min-height:44px; }
  .cx-list li { display:grid; grid-template-columns:auto minmax(0, 1fr) auto; gap:var(--app-space-2) var(--app-space-3); }
  .cx-glyph { grid-column:1; grid-row:1; }
  .cx-copy { grid-column:2; }
  .cx-list :deep(.cx-icon) { grid-area:1 / 3; --app-icon-button:44px; }
  .cx-caps, .cx-state { grid-column:2 / -1; max-width:none; justify-content:flex-start; text-align:left; }
  .cx-submit small { flex-basis:100%; text-align:left; }
  .cx-copyline { --app-icon-button:40px; gap:var(--app-space-1); }
  .cx-copyline code { padding-inline:var(--app-space-2); }
  .cx-config { white-space:pre-wrap; }
}
</style>
