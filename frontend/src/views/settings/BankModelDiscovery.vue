<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { createModel, type ModelConfig } from '@/api/model'
import { get, post } from '@/utils/request'

type Gateway = { base_url: string; models_url: string }
type Reply<T> = { success: boolean; data: T }
type Purpose = 'KnowledgeQA' | 'Embedding' | 'Rerank'
type Candidate = {
  name: string
  selected: boolean
  type: Purpose | ''
  dimension: number | ''
  result: '' | 'saving' | 'checking' | 'passed' | 'failed' | 'unknown' | 'unsaved'
}
const props = defineProps<{ existing: ModelConfig[]; initialBase?: string; initialProvider?: string; initialPurpose?: string }>()
const emit = defineEmits<{ close: []; completed: []; manual: [] }>()
const admin = '/api/v1/bank/space/admin'
const purposes = { KnowledgeQA: '文本', Embedding: '向量', Rerank: '重排' } as const
const results = {
  saving: '正在保存…', checking: '已保存，正在检测…', passed: '已保存，检测通过',
  failed: '已保存，检测未通过', unknown: '已保存，检测请求失败', unsaved: '保存未确认，请核对模型列表',
}
const gateways = ref<Gateway[]>([])
const selectedGateway = ref(validUrl(props.initialBase || '') ? props.initialBase! : '')
const base = computed(() => selectedGateway.value.trim().replace(/\/$/, ''))
const gateway = computed(() => gateways.value.find(item => item.base_url === base.value))
const invalidCount = ref(0)
const readError = ref(false)
const registration = computed(() => validUrl(base.value) && !/[,\\%?#\s]|\/models$/i.test(base.value)
  ? `KXZ_MODEL_DISCOVERY_GATEWAYS=${base.value}` : '')
const copyStatus = ref('')
const truncated = ref(false)
const requestedPurpose = computed(() => purposes[props.initialPurpose as Purpose])
const pathConfirmed = ref(false)
const keyInput = ref<HTMLInputElement>()
const keyEntered = ref(false)
const candidates = ref<Candidate[]>([])
const confirmed = ref(false)
const loading = ref(true)
const discovering = ref(false)
const importing = ref(false)
const finished = ref(false)
const message = ref('')
let request = new AbortController()

function validUrl(value: string) {
  try {
    const url = new URL(value)
    return /^https?:\/\//.test(value) && !url.username && !url.password &&
      !url.hash && !url.search && !/[?#\\\s]/.test(value) && value.trim() === value
  } catch {
    return false
  }
}

async function loadGateways() {
  resetSession()
  pathConfirmed.value = false
  const { signal } = request
  loading.value = true
  readError.value = false
  gateways.value = []
  invalidCount.value = 0
  try {
    const reply = await get<Reply<Gateway[]> & { invalid_count?: number }>(`${admin}/gateways`, { signal })
    if (signal.aborted) return
    if (!reply?.success || !Array.isArray(reply.data)) throw new Error()
    gateways.value = reply.data.filter(item => item && validUrl(item.base_url) && validUrl(item.models_url) &&
      item.models_url === `${item.base_url}/models`)
    invalidCount.value = Number(reply.invalid_count || 0) + reply.data.length - gateways.value.length
  } catch {
    if (!signal.aborted) readError.value = true
  } finally {
    if (!signal.aborted) loading.value = false
  }
}

async function copyRegistration() {
  const line = registration.value
  try {
    await navigator.clipboard.writeText(line)
    if (line === registration.value) copyStatus.value = '已复制，请部署人员核准后合并到现有名单。'
  } catch {
    copyStatus.value = '请选中配置行手动复制。'
  }
}

function manual() {
  close()
  emit('manual')
}

function duplicate(row: Candidate) {
  const base = gateway.value?.base_url.replace(/\/+$/, '')
  return props.existing.some(model => model.source === 'remote' && !model.is_builtin &&
    model.name === row.name && model.type === row.type && model.parameters.base_url?.replace(/\/+$/, '') === base)
}

function issue(row: Candidate) {
  if (!row.type || !Object.hasOwn(purposes, row.type)) return '请选择用途'
  if (duplicate(row)) return '当前工作区已有同地址、同用途的模型，请取消勾选。'
  if (row.type === 'Embedding' && (!Number.isInteger(row.dimension) || !row.dimension ||
      row.dimension < 128 || row.dimension > 4096)) return '请填写 128 至 4096 之间的整数维度'
  return ''
}

const selection = computed(() => candidates.value.filter(row => row.selected))
const ready = computed(() => !!gateway.value && pathConfirmed.value && selection.value.length > 0 &&
  !importing.value && !finished.value && selection.value.every(row => !issue(row)))
const passed = computed(() => candidates.value.filter(row => row.result === 'passed').length)
const saved = computed(() => candidates.value.filter(row => ['passed', 'failed', 'unknown'].includes(row.result)).length)
watch(() => selection.value.map(row => [row.name, row.type, row.dimension]), () => {
  confirmed.value = false
}, { flush: 'sync' })

function discoveryError(reason: any) {
  const status = reason?.$httpStatus ?? reason?.status
  if (status === 401 || (status === 400 && reason?.message === '网关认证失败，请检查 API Key 和访问权限')) {
    return '网关认证失败，请核对本次 API Key 和访问权限后重试。'
  }
  switch (status) {
    case 403: return '当前账号或密钥无权访问该网关，请核对权限。'
    case 400:
    case 422: return '网关地址或请求参数未通过校验，请重新打开并确认路径。'
    case 429: return '请求过于频繁，请稍后重试。'
    case 502:
      if (reason?.message === '网关要求重定向，请配置最终地址') return '网关要求重定向，已停止访问。请联系管理员配置最终地址。'
      if (reason?.message === '网关未提供该模型列表接口，请核对地址前缀') return '网关未提供模型列表接口，请核对地址前缀或手动添加模型。'
      return '暂时无法获取模型列表，请核对网关地址和服务状态。'
    case 504: return '网关响应超时，请稍后重试。'
    default: return '未能获取模型列表，请核对网关、密钥和服务状态后重试。'
  }
}

function displayName(name: string, base: string) {
  const address = new URL(base)
  const label = address.host + address.pathname.replace(/\/+$/, '')
  const suffix = ` · ${label.length > 48 ? `${label.slice(0, 26)}…${label.slice(-21)}` : label}`
  return name.slice(0, 100 - suffix.length) + suffix
}

function discoverySession() {
  let key = ''
  let expiry: ReturnType<typeof setTimeout> | undefined
  function clear() {
    clearTimeout(expiry)
    key = ''
    if (keyInput.value) keyInput.value.value = ''
    keyEntered.value = false
  }

  function expireLater() {
    clearTimeout(expiry)
    expiry = setTimeout(() => {
      if (importing.value) return
      resetSession()
      pathConfirmed.value = false
      message.value = '本次连接已超时，请重新核对地址并输入密钥。'
    }, 10 * 60_000)
  }

  async function discover() {
    const target = gateway.value
    if (!target || !pathConfirmed.value || discovering.value || importing.value || candidates.value.length) return
    key = keyInput.value?.value.trim() ?? ''
    if (!key) return
    expireLater()
    if (keyInput.value) keyInput.value.value = ''
    keyEntered.value = false
    const { signal } = request
    message.value = ''
    discovering.value = true
    try {
      const reply = await post<Reply<{ models: string[]; truncated?: boolean }>>(`${admin}/model-discovery`, {
        base_url: target.base_url, models_url: target.models_url, api_key: key,
      }, { signal, validateStatus: (status: number) => status === 401 || (status >= 200 && status < 300) })
      if (signal.aborted) return
      if (reply?.success !== true || !Array.isArray(reply.data?.models)) throw reply
      truncated.value = reply.data.truncated === true
      const names = new Set(reply.data.models.filter(name => typeof name === 'string' && name.trim() &&
        name === name.trim() && name.length <= 100 && !name.includes(key) && !/[\u0000-\u001f\u007f]/.test(name)))
      candidates.value = Array.from(names, name => ({ name, selected: false, type: '', dimension: '', result: '' }))
      if (!names.size) message.value = '网关未返回可导入的模型，请核对密钥权限，或返回模型服务手动添加。'
    } catch (reason) {
      if (!signal.aborted) message.value = discoveryError(reason)
    } finally {
      if (!signal.aborted) {
        discovering.value = false
        if (!candidates.value.length) clear()
      }
    }
  }

  async function importSelected() {
    const target = gateway.value
    if (!target || !key || !confirmed.value || !ready.value) return
    const { signal } = request
    const batch = selection.value.map(row => ({ row, type: row.type as Purpose, dimension: Number(row.dimension) }))
    importing.value = true
    try {
      for (const { row, type, dimension } of batch) {
        if (signal.aborted) return
        row.result = 'saving'
        try {
          const model = await createModel({
            name: row.name, display_name: displayName(row.name, target.base_url), type, source: 'remote',
            parameters: {
              provider: 'generic', base_url: target.base_url, api_key: key,
              ...(type === 'Embedding' ? {
                embedding_parameters: { dimension, truncate_prompt_tokens: 0, supports_dimension_override: false },
              } : {}),
            },
          })
          if (signal.aborted) return
          if (!model?.id) throw new Error()
          row.result = 'checking'
          const reply = await post<Reply<{ ok: boolean }>>(`${admin}/model-check`, { id: model.id }, { signal })
          if (signal.aborted) return
          if (reply?.success !== true || typeof reply.data?.ok !== 'boolean') throw new Error()
          row.result = reply.data.ok ? 'passed' : 'failed'
        } catch {
          if (signal.aborted) return
          row.result = row.result === 'checking' ? 'unknown' : 'unsaved'
        }
      }
    } finally {
      if (!signal.aborted) {
        clear()
        importing.value = false
        finished.value = true
        confirmed.value = false
        emit('completed')
      }
    }
  }
  return { clear, discover, importSelected, expireLater }
}

const { clear, discover, importSelected, expireLater } = discoverySession()
function resetSession() {
  request.abort()
  request = new AbortController()
  clear()
  message.value = ''
  truncated.value = false
  copyStatus.value = ''
  candidates.value = []
  discovering.value = false
  finished.value = false
  confirmed.value = false
}
watch(selectedGateway, () => {
  pathConfirmed.value = false
  resetSession()
}, { flush: 'sync' })
watch(pathConfirmed, value => { if (!value) resetSession() }, { flush: 'sync' })

function close() {
  if (importing.value) return
  request.abort()
  clear()
  emit('close')
}
onMounted(loadGateways)
onBeforeUnmount(() => { request.abort(); clear() })
</script>

<template>
  <SettingDrawer visible :title="initialBase ? '获取模型' : '添加服务商'" :description="requestedPurpose ? `配置${requestedPurpose}模型` : '选择获批连接或输入服务地址，先获取候选，再按需配置。'"
    width="620px" :z-index="2300" :cancel-disabled="importing" :close-on-overlay-click="!importing"
    :close-on-esc-keydown="!importing" @update:visible="visible => { if (!visible) close() }">
    <section class="discovery" aria-label="服务商模型发现">
      <div v-if="loading" role="status">正在读取获批网关…</div>
      <template v-else>
        <label class="field" for="discovery-address">服务地址</label>
        <input id="discovery-address" v-model="selectedGateway" type="url" spellcheck="false" autocomplete="off"
          placeholder="https://gateway.example/v1" :disabled="importing" />
        <template v-if="gateways.length">
          <label class="field" for="discovery-gateway">获批网关</label>
          <select id="discovery-gateway" :value="gateway?.base_url || ''" :disabled="importing"
            @change="selectedGateway = ($event.target as HTMLSelectElement).value">
            <option value="" disabled>请选择网关</option>
            <option v-for="item in gateways" :key="item.base_url" :value="item.base_url">{{ item.base_url }}</option>
          </select>
        </template>
        <div v-if="!gateway || invalidCount" class="notice" role="status">
          <span v-if="readError">无法读取获批网关，请稍后重试。</span>
          <span v-else-if="invalidCount">{{ invalidCount }} 项部署配置无效，请核对地址和出站策略。</span>
          <span v-else-if="!gateways.length">暂无获批网关。首次连接需由部署人员登记。</span>
          <span v-else>{{ base ? '此服务前缀尚未获批。' : '选择连接后可核对请求路径。' }}</span>
          <button type="button" :disabled="importing" @click="loadGateways">刷新名单</button>
        </div>
        <div v-if="base && !gateway && !readError" class="registration">
          <template v-if="registration">
            <span>待核准的发现路径</span>
            <code>{{ base }}/models</code>
            <code>{{ registration }}</code>
            <button type="button" @click="copyRegistration">复制无密钥配置</button>
            <span role="status">{{ copyStatus }}</span>
          </template>
          <span v-else>请填写服务前缀，不含账号、密钥、参数或末尾的 /models。</span>
        </div>
        <template v-if="gateway">
          <div class="paths">
            <div><span>服务地址</span><code id="discovery-base-url">{{ gateway.base_url }}</code></div>
            <div><span>发现路径</span><code id="discovery-models-url">{{ gateway.models_url }}</code></div>
          </div>
          <label class="consent">
            <input id="discovery-confirm-path" v-model="pathConfirmed" type="checkbox" :disabled="importing" />
            <span>已核对完整路径，同意向该网关发送本次密钥。</span>
          </label>
          <template v-if="pathConfirmed && !candidates.length">
            <label class="field" for="discovery-key">本次 API Key</label>
            <div class="key-line">
              <input id="discovery-key" ref="keyInput" type="password" autocomplete="new-password" spellcheck="false"
                autocapitalize="off" placeholder="请输入本次密钥" :disabled="discovering"
                @input="keyEntered = !!keyInput?.value.trim(); expireLater()" />
              <button id="discovery-fetch" class="primary" type="button" :disabled="!keyEntered || discovering"
                @click="discover">{{ discovering ? '发现中…' : '获取模型' }}</button>
            </div>
            <p>切换网关或关闭抽屉会清空密钥。获取列表不会保存模型。</p>
          </template>
        </template>
      </template>
      <div v-if="message" class="notice" role="alert">
        <span>{{ message }}</span>
      </div>
      <button v-if="!candidates.length && !discovering" type="button" class="link manual" @click="manual">从厂商目录选择或手动添加</button>
      <template v-if="candidates.length">
        <p v-if="truncated" role="status">仅显示部分候选，未列出的模型可从目录或手动添加。</p>
        <header>
          <h3>可选模型 · {{ candidates.length }}</h3>
          <button v-if="!importing && !finished" class="link" type="button" @click="resetSession">重新输入密钥</button>
        </header>
        <p v-if="!finished">逐项勾选并指定用途，向量维度请以服务商说明为准。检测失败的模型仍保留在当前工作区。</p>
        <p v-else role="status">已保存 {{ saved }} 项，检测通过 {{ passed }} 项。可在模型服务中核对配置并重新检测。</p>
        <div class="candidate-list">
          <div v-for="row in candidates" :key="row.name" class="discovery-row" :class="{ picked: row.selected }">
            <label class="candidate">
              <input v-model="row.selected" class="discovery-select" type="checkbox" :disabled="importing || finished" />
              <BankModelIcon :model="row.name" :size="16" />
              <span>{{ row.name }}</span>
            </label>
            <div class="row-fields">
              <select v-model="row.type" class="discovery-type" :aria-label="`${row.name} 的用途`" :disabled="importing || finished">
                <option value="" disabled>选择用途</option>
                <option v-for="(label, type) in purposes" :key="type" :value="type">{{ label }}</option>
              </select>
              <input v-if="row.type === 'Embedding'" v-model.number="row.dimension" class="discovery-dimension"
                type="number" min="128" max="4096" step="1" placeholder="维度" :aria-label="`${row.name} 的向量维度`"
                :disabled="importing || finished" />
            </div>
            <span v-if="row.result" class="discovery-result" role="status" :data-result="row.result">{{ results[row.result] }}</span>
            <span v-else-if="row.selected && issue(row)" class="issue">{{ issue(row) }}</span>
          </div>
        </div>
      </template>
    </section>
    <template v-if="candidates.length && !finished" #footer-extra>
      <label class="consent">
        <input id="discovery-confirm-import" v-model="confirmed" type="checkbox" :disabled="!ready" />
        <span>确认仅为所选 {{ selection.length }} 项保存本次密钥。仅新增工作区私有模型，不覆盖已有配置。</span>
      </label>
    </template>
    <template #footer-right>
      <button id="discovery-close" type="button" :disabled="importing" @click="close">{{ finished ? '完成' : '取消' }}</button>
      <button v-if="!finished" id="discovery-import" type="button" class="primary"
        :disabled="!ready || !confirmed" @click="importSelected">{{ importing ? '正在导入…' : '保存并检测' }}</button>
    </template>
  </SettingDrawer>
</template>

<style scoped>
.discovery { container-type:inline-size; display:grid; grid-template-columns:minmax(0,1fr); gap:var(--app-space-2); color:var(--app-ink); font-size:var(--app-text-base) }
.registration{display:grid;justify-items:start;gap:6px;font-size:var(--app-text-sm);color:var(--app-ink-2);min-width:0}
.registration code{max-width:100%}
.manual{justify-self:start}
.field, h3 { margin:var(--app-space-2) 0 0; font-size:var(--app-text-base); font-weight:500 }
.field:first-child { margin-top:0 }
input:not([type=checkbox]), select, button {
  box-sizing:border-box; min-width:0; min-height:32px; padding:0 var(--app-space-3);
  border:1px solid var(--app-line-strong); border-radius:var(--app-radius-md); background:var(--app-bg);
  font:inherit; color:var(--app-ink);
}
button, select, input[type=checkbox] { cursor:pointer }
button { font-size:var(--app-text-base); white-space:nowrap }
button.primary { color:var(--app-bg); background:var(--app-ink); border-color:var(--app-ink) }
button.link { padding:0; border:0; background:none; color:var(--app-ink-2); font-size:var(--app-text-sm) }
button:hover:enabled { opacity:.8 }
button:disabled, input:disabled, select:disabled { opacity:.5; cursor:default }
input:focus-visible, select:focus-visible, button:focus-visible { outline:2px solid var(--app-ink); outline-offset:2px }
input[type=checkbox] { flex:none; accent-color:var(--app-ink); margin:3px 0 0; width:14px; height:14px }
.paths, .candidate-list { border:1px solid var(--app-line); border-radius:var(--app-radius-lg); overflow:hidden }
.paths { display:grid; gap:var(--app-space-2); padding:var(--app-space-3); background:var(--app-surface) }
.paths div { display:grid; grid-template-columns:64px minmax(0,1fr); font-size:var(--app-text-sm); color:var(--app-ink-2) }
code { overflow-wrap:anywhere; color:var(--app-ink); font-size:var(--app-text-sm) }
.consent, .candidate, .row-fields, header, .notice { display:flex; align-items:center; gap:var(--app-space-2) }
.consent, .candidate { align-items:flex-start; cursor:pointer; line-height:1.6 }
.consent, p, .notice, .issue, .discovery-result { color:var(--app-ink-2); font-size:var(--app-text-sm); margin:0; line-height:1.65 }
.key-line { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:var(--app-space-2) }
#discovery-key::-ms-reveal { display:none }
header, .notice { justify-content:space-between }
header { margin-top:var(--app-space-2) }
h3 { margin:0; font-weight:600 }
.notice { padding:var(--app-space-3); border-radius:var(--app-radius-md); background:var(--app-surface) }
.discovery-row { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:var(--app-space-1) var(--app-space-3); padding:var(--app-space-3); align-items:center }
.discovery-row + .discovery-row { border-top:1px solid var(--app-line) }
.picked { background:var(--app-surface) }
.candidate span { overflow-wrap:anywhere }
.row-fields { font-size:var(--app-text-sm) }
.row-fields select { width:108px }
.row-fields input { width:92px }
.issue, .discovery-result { grid-column:1/-1; margin-left:22px }
.discovery-result { font-weight:500; color:var(--app-ink) }
.discovery-result:is([data-result=failed], [data-result=unknown], [data-result=unsaved]) { color:var(--app-warning-ink, #85501e) }
@container (max-width:460px) {
  .discovery-row { grid-template-columns:minmax(0,1fr); gap:var(--app-space-2) }
  .row-fields { margin-left:22px; flex-wrap:wrap }
  .row-fields select, .row-fields input { flex:1; min-width:88px }
}
</style>
