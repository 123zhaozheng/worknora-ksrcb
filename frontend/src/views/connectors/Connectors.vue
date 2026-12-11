<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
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
const loading = ref(false), error = ref('')

type Dialog = 'none' | 'new' | 'issued' | 'revoke'
const dialog = ref<Dialog>('none')
const app = ref(''), picked = ref<string[]>([]), caps = ref<CapabilityKey[]>([...defaultCapabilities])
const working = ref(false), problem = ref(''), copied = ref('')
const issued = ref<{ url: string; token: string; name: string } | null>(null)
const showToken = ref(false)
const target = ref<Connection | null>(null)

const allIds = computed(() => libraries.value.map((l) => l.kb_id))
const allPicked = computed(() => allIds.value.length > 0 && allIds.value.every((id) => picked.value.includes(id)))
const pickedKinds = computed<LibraryKind[]>(() => {
  const kinds = new Set<LibraryKind>()
  for (const l of libraries.value) if (picked.value.includes(l.kb_id)) kinds.add(l.kind)
  return [...kinds]
})
const libraryOptions = computed(() => {
  const group = (kind: LibraryKind, label: string) => {
    const children = libraries.value.filter((l) => l.kind === kind).map((l) => ({ label: l.title || '未命名知识库', value: l.kb_id }))
    return children.length ? [{ group: label, children }] : []
  }
  return [...group('personal', '我的知识库'), ...group('published', '部门已发布资料（只读）')]
})
// Draft capabilities only make sense for personal libraries.
const offeredCaps = computed(() => capabilities.filter((c) => c.read || pickedKinds.value.includes('personal')))
const tools = computed(() => toolsFor(caps.value.filter((k) => offeredCaps.value.some((c) => c.key === k)), pickedKinds.value) as PersonalTool[])
const nameOk = computed(() => app.value.trim().length > 0 && Array.from(app.value.trim()).length <= 40)
const readOk = computed(() => caps.value.some((k) => capabilities.find((c) => c.key === k)?.read))
const canSave = computed(() => usable.value && nameOk.value && picked.value.length > 0 && readOk.value && tools.value.length > 0 && !working.value)

let epoch = 0
async function refresh() {
  const gen = ++epoch
  loading.value = true; error.value = ''
  if (!usable.value) { libraries.value = []; connections.value = []; loading.value = false; return }
  const [c, l] = await Promise.allSettled([listConnections(), listConnectorLibraries()])
  if (gen !== epoch) return
  connections.value = c.status === 'fulfilled' ? c.value : []
  libraries.value = l.status === 'fulfilled' ? l.value : []
  if (c.status !== 'fulfilled') error.value = '未能读取连接列表。'
  else if (l.status !== 'fulfilled') error.value = '未能读取可见知识库。'
  loading.value = false
}
function forget() {
  dialog.value = 'none'; problem.value = ''; copied.value = ''; showToken.value = false
  issued.value = null; target.value = null
}
function open() {
  forget()
  app.value = ''; picked.value = [...allIds.value]; caps.value = [...defaultCapabilities]
  dialog.value = 'new'
}
function togglePickAll() { picked.value = allPicked.value ? [] : [...allIds.value] }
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
    working.value = false
  }
}
const config = computed(() => issued.value ? JSON.stringify({
  mcpServers: { kunxiaozhi: { type: 'streamable-http', url: issued.value.url, headers: { Authorization: 'Bearer ' + issued.value.token } } },
}, null, 2) : '')
async function copy(value: string, caption: string) {
  try { await navigator.clipboard.writeText(value); copied.value = caption + '已复制' } catch { copied.value = '无法复制，请手动选中后复制' }
}

const inactive = (c: Connection) => !!c.revoked_at || new Date(c.expires_at).getTime() <= Date.now()
const day = (s: string) => new Date(s).toLocaleDateString('zh-CN')
function scopeText(c: Connection) {
  const names = c.libraries.map((l) => l.title || '未命名知识库')
  if (!names.length) return '无知识库'
  return names.length <= 2 ? names.join('、') : names.slice(0, 2).join('、') + ` 等 ${names.length} 个知识库`
}
function stateText(c: Connection) {
  if (c.revoked_at) return '已撤销'
  if (new Date(c.expires_at).getTime() <= Date.now()) return '已过期'
  return '到期 ' + day(c.expires_at)
}

watch([() => auth.currentUserId, () => auth.effectiveTenantId, usable], () => { forget(); void refresh() }, { immediate: true, flush: 'sync' })
onBeforeUnmount(() => { ++epoch; forget() })
defineExpose({ open, issue, picked, caps, app, tools, offeredCaps, canSave, libraries, togglePickAll, allPicked })
</script>

<template>
  <main class="connectors" aria-labelledby="connectors-title">
    <div class="connectors__body">
      <header class="cx-head">
        <div>
          <h1 id="connectors-title">连接器</h1>
          <p>把你能看到的知识库开放给外部 AI 应用（MCP）。每个连接有独立的地址和令牌，7 天后失效，可随时撤销。</p>
        </div>
        <button v-if="usable" data-testid="connection-new" type="button" class="cx-primary" :disabled="loading || !libraries.length" @click="open">
          <t-icon name="add" size="16px" aria-hidden="true" />新建连接
        </button>
      </header>

      <section class="cx-section" aria-labelledby="cx-mine">
        <h2 id="cx-mine">我的连接 <small v-if="connections.length">{{ connections.length }}</small></h2>
        <p v-if="loading" class="cx-status" role="status"><t-loading size="16px" />正在读取连接…</p>
        <p v-else-if="error" class="cx-status" role="status">
          <t-icon name="error-circle" size="16px" aria-hidden="true" />{{ error }}
          <button type="button" class="cx-link" @click="refresh">重试</button>
        </p>
        <div v-else-if="!connections.length" class="cx-empty" role="status">
          <span class="cx-empty__icon" aria-hidden="true"><t-icon name="link" size="22px" /></span>
          <p>{{ libraries.length ? '还没有连接。新建一个，把知识库交给外部应用使用。' : '暂无可开放给应用的知识库。' }}</p>
        </div>
        <ul v-else class="cx-list">
          <li v-for="c in connections" :key="c.id" :class="{ 'is-off': inactive(c) }">
            <span class="cx-glyph" aria-hidden="true"><t-icon name="app" size="18px" /></span>
            <div class="cx-copy">
              <strong>{{ c.app_name }}</strong>
              <small :title="c.libraries.map(l => l.title).join('、')">{{ scopeText(c) }}</small>
            </div>
            <span class="cx-caps" aria-label="允许的能力">
              <span v-for="cap in capabilitiesOf(c.tools)" :key="cap.key" class="cx-tag">{{ cap.label }}</span>
            </span>
            <span class="cx-state" :class="{ 'is-off': inactive(c) }">{{ stateText(c) }}</span>
            <button v-if="!inactive(c)" type="button" class="cx-icon" data-testid="connection-revoke"
              :aria-label="'撤销 ' + c.app_name" title="撤销连接" @click="askRevoke(c)">
              <t-icon name="link-unlink" size="16px" aria-hidden="true" />
            </button>
          </li>
        </ul>
      </section>

      <section class="cx-section" aria-labelledby="cx-caps">
        <h2 id="cx-caps">应用可以做什么</h2>
        <ul class="cx-rows">
          <li v-for="cap in capabilities" :key="cap.key">
            <t-icon :name="cap.icon" size="16px" aria-hidden="true" />
            <strong>{{ cap.label }}</strong><span>{{ cap.desc }}</span>
          </li>
        </ul>
        <p class="cx-note">应用只拿到解析后的文字，拿不到原件和下载地址。部门受控库只开放已发布、且策略允许对外提供的资料。管理员和员工同一规则，都只能开放自己可见的知识库。</p>
      </section>
    </div>

    <t-dialog v-if="dialog === 'new'" :visible="true" header="新建连接" width="min(480px, 94vw)" :footer="false"
      :close-on-overlay-click="!working" :close-on-esc-keydown="!working" @close="!working && forget()">
      <form class="cx-form" @submit.prevent="issue">
        <label class="cx-field">
          <span class="cx-label">应用名称</span>
          <t-input v-model="app" data-testid="connection-app" maxlength="40" placeholder="例如：昆小智 2.0" />
        </label>
        <div class="cx-field">
          <div class="cx-label-row">
            <span class="cx-label" id="cx-libs">可见知识库</span>
            <button type="button" class="cx-link" @click="togglePickAll">{{ allPicked ? '清空' : '全选' }}</button>
          </div>
          <t-select v-model="picked" aria-labelledby="cx-libs" multiple filterable clearable :min-collapsed-num="2"
            :options="libraryOptions" placeholder="选择知识库" />
          <small>默认选中你当前可见的全部 {{ libraries.length }} 个知识库。之后新建的库不会自动加入。</small>
        </div>
        <fieldset class="cx-field">
          <legend class="cx-label">允许的能力</legend>
          <label v-for="cap in offeredCaps" :key="cap.key" class="cx-check">
            <input v-model="caps" type="checkbox" :value="cap.key" />
            <span><strong>{{ cap.label }}</strong><small>{{ cap.desc }}</small></span>
          </label>
          <small v-if="!readOk" class="cx-warn">至少选择一项浏览、检索或阅读。</small>
        </fieldset>
        <p v-if="problem" class="cx-error" role="alert">{{ problem }}</p>
        <footer class="cx-actions">
          <t-button variant="outline" :disabled="working" @click="forget">取消</t-button>
          <t-button type="submit" theme="primary" :loading="working" :disabled="!canSave">创建连接</t-button>
        </footer>
      </form>
    </t-dialog>

    <t-dialog v-if="dialog === 'issued' && issued" :visible="true" header="连接已创建" width="min(560px, 94vw)" :footer="false" @close="forget">
      <div class="cx-form">
        <p class="cx-banner" role="status"><t-icon name="error-circle" size="16px" aria-hidden="true" />令牌只显示这一次，关闭后无法再查看。请现在复制到「{{ issued.name }}」的 MCP 配置里。</p>
        <div class="cx-field">
          <span class="cx-label">连接地址</span>
          <div class="cx-copyline"><code>{{ issued.url }}</code><t-button variant="outline" @click="copy(issued.url, '地址')"><template #icon><t-icon name="file-copy" /></template>复制</t-button></div>
        </div>
        <div class="cx-field">
          <span class="cx-label">访问令牌</span>
          <div class="cx-copyline">
            <code>{{ showToken ? issued.token : issued.token.slice(0, 8) + '••••••••••••' }}</code>
            <t-button variant="text" shape="square" :aria-label="showToken ? '隐藏令牌' : '显示令牌'" @click="showToken = !showToken"><template #icon><t-icon :name="showToken ? 'browse-off' : 'browse'" /></template></t-button>
            <t-button variant="outline" @click="copy(issued.token, '令牌')"><template #icon><t-icon name="file-copy" /></template>复制</t-button>
          </div>
        </div>
        <div class="cx-field">
          <div class="cx-label-row"><span class="cx-label">MCP 配置示例</span><button type="button" class="cx-link" @click="copy(config, '配置')">复制配置</button></div>
          <pre class="cx-config">{{ config }}</pre>
        </div>
        <p v-if="copied" class="cx-hint" role="status">{{ copied }}</p>
        <footer class="cx-actions"><t-button theme="primary" @click="forget">完成</t-button></footer>
      </div>
    </t-dialog>

    <t-dialog v-if="dialog === 'revoke' && target" :visible="true" header="撤销连接" width="min(420px, 94vw)" :footer="false"
      :close-on-overlay-click="!working" @close="!working && forget()">
      <div class="cx-form">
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
.connectors { flex:1; min-height:0; min-width:0; overflow:auto; background:var(--app-surface); color:var(--app-ink); }
.connectors__body { max-width:var(--app-page-max); margin-inline:auto; padding:var(--app-space-6) var(--app-page-pad) var(--app-space-10); }
.cx-head { display:flex; align-items:flex-start; justify-content:space-between; gap:var(--app-space-4); }
.cx-head h1 { margin:0; font-size:var(--app-page-title); font-weight:600; line-height:1.3; }
.cx-head p { margin:var(--app-space-1) 0 0; max-width:60ch; color:var(--app-ink-2); line-height:22px; }
.cx-primary { flex:none; display:inline-flex; align-items:center; gap:var(--app-space-2); min-height:var(--app-control-h); padding:0 var(--app-space-4);
  border:0; border-radius:var(--app-radius-md); background:var(--td-brand-color); color:var(--td-text-color-anti); font:inherit; font-weight:500; cursor:pointer; }
.cx-primary:hover:not(:disabled) { background:var(--td-brand-color-hover); }
.cx-primary:disabled { opacity:.5; cursor:not-allowed; }
.cx-section { margin-top:var(--app-space-8); }
.cx-section h2 { display:flex; align-items:center; gap:var(--app-space-2); margin:0 0 var(--app-space-2); padding:0 var(--app-space-1);
  font-size:var(--app-text-md); font-weight:600; color:var(--app-ink-2); }
.cx-section h2 small { display:inline-grid; place-items:center; min-width:20px; height:18px; padding:0 var(--app-space-1); box-sizing:border-box;
  border-radius:var(--app-radius-pill); background:var(--app-sidebar); font-size:var(--app-text-xs); font-weight:500; }
.cx-list, .cx-rows { list-style:none; margin:0; padding:0; border:1px solid var(--app-line); border-radius:var(--app-radius-lg); background:var(--app-surface); overflow:hidden; }
.cx-list li { display:flex; align-items:center; gap:var(--app-space-3); min-height:60px; padding:var(--app-space-2) var(--app-space-3) var(--app-space-2) var(--app-space-4);
  border-bottom:1px solid var(--app-line); transition:background-color var(--app-motion-fast) ease; }
.cx-list li:last-child, .cx-rows li:last-child { border-bottom:0; }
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
.cx-icon { display:grid; place-items:center; flex:none; width:32px; height:32px; padding:0; border:0; border-radius:var(--app-radius-sm); background:transparent; color:var(--app-ink-3); cursor:pointer; }
.cx-icon:hover { background:var(--app-line); color:var(--td-error-color); }
.cx-rows li { display:grid; grid-template-columns:16px 6em minmax(0,1fr); align-items:center; gap:var(--app-space-3); min-height:44px; padding:var(--app-space-2) var(--app-space-4); border-bottom:1px solid var(--app-line); }
.cx-rows .t-icon { color:var(--app-ink-3); }
.cx-rows strong { font-weight:500; }
.cx-rows span { color:var(--app-ink-2); }
.cx-note { margin:var(--app-space-3) var(--app-space-1) 0; color:var(--app-ink-3); font-size:var(--app-text-md); line-height:20px; }
.cx-status { display:flex; align-items:center; gap:var(--app-space-2); padding:var(--app-space-4) var(--app-space-1); margin:0; color:var(--app-ink-2); }
.cx-empty { display:grid; justify-items:center; gap:var(--app-space-3); padding:var(--app-space-8) var(--app-space-4); border:1px dashed var(--app-line-strong); border-radius:var(--app-radius-lg); color:var(--app-ink-2); text-align:center; }
.cx-empty p { margin:0; }
.cx-empty__icon { display:grid; place-items:center; width:44px; height:44px; border-radius:var(--app-radius-xl); background:var(--app-sidebar); color:var(--app-ink-3); }
.cx-link { padding:0; border:0; background:none; color:var(--app-on-selected); font:inherit; font-size:var(--app-text-md); cursor:pointer; }
.cx-link:hover { text-decoration:underline; }
.connectors :is(a, button, input, summary):focus-visible, .cx-form :is(button, input):focus-visible { outline:2px solid var(--td-brand-color); outline-offset:2px; }

/* 浮层表单：标签在上，字段 36px，帮助文字在下，主次按钮固定在底部右侧。 */
.cx-form { display:grid; gap:var(--app-space-5); color:var(--app-ink); }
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
.cx-field small.cx-warn { color:var(--td-warning-color); }
.cx-error { color:var(--td-error-color); }
.cx-actions { display:flex; justify-content:flex-end; gap:var(--app-space-2); padding-top:var(--app-space-2); }
.cx-banner { display:flex; align-items:flex-start; gap:var(--app-space-2); padding:var(--app-space-2) var(--app-space-3); border-radius:var(--app-radius-md); background:color-mix(in srgb, var(--td-warning-color) 12%, transparent); color:var(--app-ink); }
.cx-banner .t-icon { flex:none; margin-top:3px; color:var(--td-warning-color); }
.cx-copyline { display:flex; align-items:center; gap:var(--app-space-2); }
.cx-copyline code, .cx-config { flex:1; min-width:0; padding:var(--app-space-2) var(--app-space-3); border:1px solid var(--app-line); border-radius:var(--app-radius-md); background:var(--app-bg);
  font:var(--app-text-sm)/1.6 var(--app-font-family-mono); overflow-wrap:anywhere; }
.cx-config { margin:0; max-height:180px; overflow:auto; white-space:pre; }
.cx-hint { color:var(--app-on-selected); font-size:var(--app-text-sm); }
@media (max-width:720px) {
  .connectors__body { padding:var(--app-space-4) var(--app-space-4) var(--app-space-8); }
  .cx-head { flex-direction:column; }
  .cx-list li { flex-wrap:wrap; }
  .cx-caps { max-width:none; justify-content:flex-start; order:5; flex-basis:100%; padding-left:44px; }
  .cx-rows li { grid-template-columns:16px minmax(0,1fr); }
  .cx-rows span { grid-column:2; }
}
</style>
