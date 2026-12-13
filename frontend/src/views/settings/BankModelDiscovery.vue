<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import SettingDrawer from '@/components/settings/SettingDrawer.vue'
import BankModelIcon from '@/components/BankModelIcon.vue'
import { createModel, type ModelConfig } from '@/api/model'
import { get, post } from '@/utils/request'
import type { ModelProviderOption } from '@/api/initialization'
import {
  availablePurposes, bankCandidate, candidateSignature, compatibleProviders, draftCandidate, matchesBuiltin,
  paths, purposes, validCandidateID, type BankCandidate, type Candidate, type Purpose,
} from './bankModelCandidates'

type Gateway = { base_url: string; models_url: string }
type Reply<T> = { success: boolean; data: T }
const props = defineProps<{
  existing: ModelConfig[]; initialBase?: string; initialProvider?: string; initialPurpose?: string
  providers?: ModelProviderOption[]
}>()
const emit = defineEmits<{ close: []; completed: []; manual: []; existing: [id: string]; release: [items: BankCandidate[]] }>()
const admin = '/api/v1/bank/space/admin'
const provider = ref(props.initialProvider || 'generic')
const vendor = computed(() => props.providers?.find(item => item.value === provider.value))
const compatible = computed(() => compatibleProviders.has(provider.value))
const supported = computed(() => availablePurposes(vendor.value))
const query = ref('')
const manualID = ref('')
const checking = ref('')
const consent = ref(false)
const busy = computed(() => !!checking.value || importing.value)
const results = {
  saving: '正在保存…', checking: '已保存，正在检测…', passed: '已保存，检测通过',
  failed: '已保存，检测未通过', unknown: '已保存，检测请求失败', unsaved: '保存未确认，请核对模型列表',
  expired: '未保存，本次密钥已超时',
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
const visibleCandidates = computed(() => finished.value ? selection.value : candidates.value.filter(row =>
  row.name.toLowerCase().includes(query.value.trim().toLowerCase())))
const confirmed = ref(false)
const destination = ref<'bank' | 'workspace' | ''>('')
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

function changeProvider(value: string) {
  provider.value = value
  const urls = vendor.value?.defaultUrls
  const proposed = urls?.chat || urls?.embedding || ''
  selectedGateway.value = validUrl(proposed) ? proposed : ''
}

function targetURL(row: Candidate) {
  if (provider.value === 'openai' && row.type === 'KnowledgeQA' && gateway.value &&
      new URL(gateway.value.base_url).hostname === 'api.openai.com') return base.value + '/responses'
  return row.type ? base.value + paths[row.type] : ''
}

function verified(row: Candidate) {
  return row.checked === candidateSignature(row)
}

function existingModel(row: Candidate) {
  const base = gateway.value?.base_url.replace(/\/+$/, '')
  return props.existing.find(model => model.source === 'remote' && !model.is_builtin &&
    (model.parameters.provider || 'generic') === provider.value && model.name === row.name &&
    model.type === row.type && model.parameters.base_url?.replace(/\/+$/, '') === base)
}

function duplicate(row: Candidate) {
  return !!existingModel(row)
}

function viewExisting(row: Candidate) {
  const id = existingModel(row)?.id
  if (!id || busy.value) return
  close()
  emit('existing', id)
}

function issue(row: Candidate) {
  if (!row.type || !supported.value.includes(row.type)) return '请选择用途'
  if (destination.value !== 'bank' && duplicate(row)) return '当前工作区已有同地址、同用途的模型，请取消勾选。'
  if (row.type === 'Embedding' && (!Number.isInteger(row.dimension) || !row.dimension ||
      row.dimension < 128 || row.dimension > 4096)) return '请填写 128 至 4096 之间的整数维度'
  return ''
}

const selection = computed(() => candidates.value.filter(row => row.selected))
const verifiedAll = computed(() => selection.value.length > 0 && selection.value.every(verified))
const bankItems = computed(() => ready.value && destination.value === 'bank'
  ? selection.value.map(row => bankCandidate(row, provider.value, base.value)) : [])
const needsDeployment = computed(() => bankItems.value.filter(item =>
  !props.existing.some(model => matchesBuiltin(item, model))).length)
const targets = computed(() => [...new Set(selection.value.map(targetURL).filter(Boolean))])
const canProbe = computed(() => compatible.value && !busy.value && !finished.value && selection.value.length > 0 &&
  selection.value.every(row => !row.unsupported && !!row.type && supported.value.includes(row.type)))
const ready = computed(() => !!gateway.value && pathConfirmed.value && selection.value.length > 0 &&
  !busy.value && !finished.value && selection.value.every(row => !issue(row) && verified(row)))
const passed = computed(() => candidates.value.filter(row => row.result === 'passed').length)
const saved = computed(() => candidates.value.filter(row => ['passed', 'failed', 'unknown'].includes(row.result)).length)
watch(() => selection.value.map(row => [row.name, row.type, row.dimension]), () => {
  confirmed.value = false
  destination.value = ''
}, { flush: 'sync' })
watch(destination, () => { confirmed.value = false }, { flush: 'sync' })
watch(() => selection.value.map(row => [row.name, row.type]), () => {
  consent.value = false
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
      if (importing.value) {
        clear()
        message.value = '本次密钥已超时。当前请求结束后停止保存，请核对结果并重新选择未保存项。'
        return
      }
      resetSession()
      pathConfirmed.value = false
      message.value = '本次连接已超时，请重新核对地址并输入密钥。'
    }, 10 * 60_000)
  }

  function begin() {
    const target = gateway.value
    if (!target || !compatible.value || !pathConfirmed.value || discovering.value || busy.value || candidates.value.length) return
    key = keyInput.value?.value.trim() ?? ''
    if (!key) return
    expireLater()
    if (keyInput.value) keyInput.value.value = ''
    keyEntered.value = false
    message.value = ''
    return target
  }

  function addOffline() {
    const name = manualID.value.trim()
    if (name && !validCandidateID(name)) {
      message.value = '请核对模型 ID，仅输入模型标识，不含网址或参数。'
      return
    }
    const names = name ? [name] : Array.from(new Set(vendor.value?.models?.map(entry => entry.id).filter(validCandidateID)))
    if (!names.length || !begin()) return
    candidates.value = names.filter(item => !item.toLowerCase().includes(key.toLowerCase()))
      .map(item => draftCandidate(item, name ? '手动' : '目录', vendor.value))
    manualID.value = ''
    if (!candidates.value.length) clear()
  }

  async function discover() {
    const target = begin()
    if (!target) return
    const { signal } = request
    discovering.value = true
    try {
      const reply = await post<Reply<{ models: string[]; truncated?: boolean; purposes?: Record<string, string> }>>(`${admin}/model-discovery`, {
        base_url: target.base_url, models_url: target.models_url, api_key: key,
      }, { signal, validateStatus: (status: number) => status === 401 || (status >= 200 && status < 300) })
      if (signal.aborted) return
      if (reply?.success !== true || !Array.isArray(reply.data?.models)) throw reply
      truncated.value = reply.data.truncated === true
      const names = new Set(reply.data.models.filter(name => typeof name === 'string' && validCandidateID(name) &&
        !name.toLowerCase().includes(key.toLowerCase())))
      candidates.value = Array.from(names, name => {
        const declared = reply.data.purposes?.[name]
        return draftCandidate(name, '在线', vendor.value, typeof declared === 'string' ? declared : undefined)
      })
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

  async function probe(only?: Candidate) {
    const target = gateway.value
    if (!target || !key || !consent.value || !canProbe.value || !pathConfirmed.value) return
    const { signal } = request
    const batch = selection.value.filter(row => only ? row === only : !verified(row))
    for (const row of batch) {
      if (signal.aborted || !row.type) return
      checking.value = row.name
      destination.value = ''
      row.checked = undefined
      row.error = ''
      confirmed.value = false
      const original = candidateSignature(row)
      try {
        const reply = await post<Reply<{ ok: boolean; dimension?: number; reason?: string }>>(`${admin}/model-candidate-check`, {
          ...target, provider: provider.value, name: row.name, type: row.type, target_url: targetURL(row), api_key: key,
        }, { signal })
        if (signal.aborted || candidateSignature(row) !== original) continue
        if (reply?.success !== true || !reply.data?.ok) {
          const reason = reply?.data?.reason
          row.error = reason && !reason.toLowerCase().includes(key.toLowerCase()) ? reason : '未通过，请核对用途和服务配置。'
          continue
        }
        if (row.type === 'Embedding') {
          const width = reply.data.dimension
          if (!width || !Number.isInteger(width) || width < 128 || width > 4096) {
            row.error = '向量维度不在支持范围内。'
            continue
          }
          if (row.dimension && row.dimension !== width) {
            row.error = `实测 ${width} 维，与预期不符，请核对后重新检测。`
            continue
          }
          row.dimension = width
        }
        row.checked = candidateSignature(row)
      } catch (error) {
        if (!signal.aborted) row.error = discoveryError(error)
      } finally {
        if (!signal.aborted) checking.value = ''
      }
    }
  }

  async function importSelected() {
    const target = gateway.value
    if (!target || !key || destination.value !== 'workspace' || !confirmed.value || !ready.value) return
    const { signal } = request
    const batch = selection.value.map(row => ({ row, type: row.type as Purpose, dimension: Number(row.dimension) }))
    importing.value = true
    try {
      for (const { row, type, dimension } of batch) {
        if (signal.aborted) return
        if (!key) {
          row.result = 'expired'
          continue
        }
        row.result = 'saving'
        try {
          const model = await createModel({
            name: row.name, display_name: displayName(row.name, target.base_url), type, source: 'remote',
            parameters: {
              provider: provider.value, base_url: target.base_url, api_key: key,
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
  return { clear, discover, importSelected, expireLater, addOffline, probe }
}

const { clear, discover, importSelected, expireLater, addOffline, probe } = discoverySession()
function configureBank() {
  const items = bankItems.value
  if (!items.length) return
  resetSession()
  emit('close')
  emit('release', items)
}
function resetSession() {
  request.abort()
  request = new AbortController()
  clear()
  message.value = ''
  truncated.value = false
  copyStatus.value = ''
  manualID.value = ''
  consent.value = false
  checking.value = ''
  query.value = ''
  candidates.value = []
  discovering.value = false
  finished.value = false
  confirmed.value = false
  destination.value = ''
}
watch([selectedGateway, provider], () => {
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
    width="660px" :z-index="2300" :cancel-disabled="importing" :close-on-overlay-click="!importing"
    :close-on-esc-keydown="!importing" @update:visible="visible => { if (!visible) close() }">
    <section class="discovery" aria-label="服务商模型发现">
      <div v-if="loading" role="status">正在读取获批网关…</div>
      <template v-else>
        <label class="field" for="discovery-provider">服务商</label>
        <div class="vendor">
          <BankModelIcon :provider="provider" :size="20" />
          <select id="discovery-provider" :value="provider" :disabled="importing" @change="changeProvider(($event.target as HTMLSelectElement).value)">
            <option value="generic">自定义 · OpenAI 兼容</option>
            <option v-if="!vendor && provider !== 'generic'" :value="provider">{{ provider }}</option>
            <template v-for="item in providers" :key="item.value">
              <option v-if="item.value !== 'generic'" :value="item.value">
                {{ item.labels?.['zh-CN'] || item.label }}{{ compatibleProviders.has(item.value) ? '' : ' · 目录配置' }}
              </option>
            </template>
          </select>
        </div>
        <p v-if="!compatible">该协议暂不支持在线发现。请使用原生编辑器选择厂商目录、部署名或本地模型。</p>
        <div v-else-if="candidates.length" class="paths">
          <div><span>发现路径</span><code>{{ gateway?.models_url }}</code></div>
        </div>
        <div v-else class="address-fields">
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
          <template v-if="pathConfirmed">
            <label class="field" for="discovery-key">本次 API Key</label>
            <div class="key-line">
              <input id="discovery-key" ref="keyInput" type="password" autocomplete="new-password" spellcheck="false"
                autocapitalize="off" placeholder="请输入本次密钥" :disabled="discovering"
                @input="keyEntered = !!keyInput?.value.trim(); expireLater()" @keydown.enter.prevent="discover()" />
              <button id="discovery-fetch" class="primary" type="button" :disabled="!keyEntered || discovering"
                @click="discover">{{ discovering ? '发现中…' : '获取模型' }}</button>
            </div>
            <p>切换网关或关闭抽屉会清空密钥。获取列表不会保存模型。</p>
            <details class="fallback">
              <summary>列表不可用时，从目录选择或输入模型 ID</summary>
              <div class="key-line">
                <input v-model="manualID" aria-label="手动模型 ID" :disabled="discovering" placeholder="可选，输入模型 ID" maxlength="100" />
                <button type="button" :disabled="!keyEntered || discovering || (!manualID.trim() && !vendor?.models?.length)"
                  @click="addOffline">{{ manualID.trim() ? '添加候选' : '加载目录' }}</button>
              </div>
              <p>预置和手填候选需要单独检测，目录不代表当前账号已获授权。</p>
            </details>
          </template>
        </template>
        </div>
      </template>
      <div v-if="message" class="notice" role="alert">
        <span>{{ message }}</span>
      </div>
      <button v-if="!candidates.length && !discovering" type="button" class="link manual" @click="manual">打开原生编辑器 · 目录或手动添加</button>
      <template v-if="candidates.length">
        <p v-if="truncated" role="status">仅显示部分候选，未列出的模型可从目录或手动添加。</p>
        <header>
          <h3>{{ finished ? `保存结果 · ${selection.length}` : `${candidates[0].source}候选 · ${candidates.length}` }}</h3>
          <button v-if="!importing && !finished" class="link" type="button" @click="resetSession">重新输入密钥</button>
        </header>
        <input v-if="!finished" v-model="query" type="search" placeholder="搜索候选模型" aria-label="搜索候选模型" />
        <p v-if="!finished">已选 {{ selection.length }} 项。请确认用途，向量维度可留空自动检测。</p>
        <p v-else role="status">已保存 {{ saved }} 项，检测通过 {{ passed }} 项。可在模型服务中核对配置并重新检测。</p>
        <div class="candidate-list">
          <p v-if="!visibleCandidates.length" class="no-result">没有匹配的候选，请更换关键词。</p>
          <div v-for="row in visibleCandidates" :key="row.name" class="discovery-row" :class="{ picked: row.selected }">
            <label class="candidate">
              <input v-model="row.selected" class="discovery-select" type="checkbox" :disabled="busy || finished || row.unsupported" />
              <BankModelIcon :provider="provider === 'generic' ? undefined : provider" :model="row.name" :size="16" />
              <span>{{ row.name }}<small v-if="!row.type || !row.selected">{{ row.hint }}</small></span>
            </label>
            <div class="row-fields">
              <button v-if="!finished && duplicate(row)" type="button" class="link" :disabled="busy" @click="viewExisting(row)">工作区已有 · 查看</button>
              <select v-if="!row.unsupported" v-model="row.type" class="discovery-type" :aria-label="`${row.name} 的用途`" :disabled="busy || finished"
                @change="row.checked = undefined; row.error = ''; row.dimension = ''">
                <option value="" disabled>选择用途</option>
                <option v-for="type in supported" :key="type" :value="type">{{ purposes[type] }}</option>
              </select>
              <input v-if="row.type === 'Embedding'" v-model.number="row.dimension" class="discovery-dimension"
                type="number" min="128" max="4096" step="1" placeholder="自动" :aria-label="`${row.name} 的向量维度`"
                :disabled="busy || finished" @input="row.checked = undefined; row.error = ''" />
              <button v-if="row.selected && !finished" type="button" :disabled="!canProbe || !consent"
                :aria-label="`检测 ${row.name}`" @click="probe(row)">{{ checking === row.name ? '检测中' : verified(row) ? '重测' : '检测' }}</button>
            </div>
            <span v-if="row.result" class="discovery-result" role="status" :data-result="row.result">{{ results[row.result] }}</span>
            <span v-else-if="row.error" class="issue" role="status">{{ row.error }}</span>
            <span v-else-if="verified(row)" class="discovery-result" data-result="passed" role="status">检测通过{{ row.type === 'Embedding' ? ` · ${row.dimension} 维` : '' }}</span>
            <span v-else-if="row.selected && !row.type" class="issue">请选择用途</span>
          </div>
        </div>
        <template v-if="!finished && targets.length">
          <div class="targets">
            <code v-for="target in targets" :key="target">{{ target }}</code>
          </div>
          <label class="consent">
            <input id="discovery-consent" v-model="consent" type="checkbox" :disabled="busy" />
            <span>确认用本次密钥向以上地址发送合成测试，调用可能计费。</span>
          </label>
        </template>
      </template>
    </section>
    <template v-if="verifiedAll && !finished && !importing" #footer-extra>
      <div class="destinations" role="radiogroup" aria-label="使用范围">
        <span>使用范围</span>
        <label><input id="discovery-workspace" v-model="destination" type="radio" value="workspace" />工作区试用</label>
        <label><input id="discovery-bank" v-model="destination" type="radio" value="bank" />配置全行</label>
      </div>
      <p v-if="destination === 'bank'">{{ bankItems.length - needsDeployment }} 项已内置，{{ needsDeployment }} 项需部署。继续将清除本次密钥。全行凭据需单独配置，默认值另行保存。</p>
      <p v-else-if="destination === 'workspace' && selection.some(duplicate)" class="issue">工作区已有相同配置，请取消重复项或查看已有模型。</p>
      <label v-else-if="destination === 'workspace'" class="consent">
        <input id="discovery-confirm-import" v-model="confirmed" type="checkbox" :disabled="!ready" />
        <span>确认仅为所选 {{ selection.length }} 项保存本次密钥。仅新增工作区私有模型，不覆盖已有配置。</span>
      </label>
    </template>
    <template #footer-right>
      <button id="discovery-close" type="button" :disabled="importing" @click="close">{{ finished ? '完成' : '取消' }}</button>
      <button v-if="candidates.length && !finished && !verifiedAll" id="discovery-probe"
        type="button" class="primary" :disabled="!canProbe || !consent" @click="probe()">{{ checking ? '检测中…' : '检测所选' }}</button>
      <button v-else-if="!finished && destination === 'bank'" id="discovery-release" type="button" class="primary"
        :disabled="!bankItems.length" @click="configureBank">查看全行配置清单</button>
      <button v-else-if="!finished && destination === 'workspace'" id="discovery-import" type="button" class="primary"
        :disabled="!ready || !confirmed" @click="importSelected">{{ importing ? '正在保存…' : '保存到工作区' }}</button>
    </template>
  </SettingDrawer>
</template>

<style scoped>
.discovery { container-type:inline-size; color:var(--app-ink); font-size:var(--app-text-base) }
.discovery,.address-fields { display:grid; grid-template-columns:minmax(0,1fr); gap:var(--app-space-2) }
.registration{display:grid;justify-items:start;gap:6px;font-size:var(--app-text-sm);color:var(--app-ink-2);min-width:0}
.registration code{max-width:100%}
.manual{justify-self:start}
.vendor{display:flex;align-items:center;gap:var(--app-space-2)}
.vendor select{flex:1}
.fallback summary{cursor:pointer;font-size:var(--app-text-sm);color:var(--app-ink-2)}
.fallback .key-line,.fallback p{margin-top:var(--app-space-2)}
.candidate small{display:block;color:var(--app-ink-2);font-size:var(--app-text-sm);margin-top:3px}
.no-result,.targets{padding:var(--app-space-2)}
.targets{display:grid;gap:4px;background:var(--app-surface);border-radius:var(--app-radius-md);font-size:var(--app-text-sm)}
.field, h3 { margin:var(--app-space-2) 0 0; font-size:var(--app-text-base); font-weight:500 }
.field:first-child { margin-top:0 }
input:not([type=checkbox],[type=radio]), select, button {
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
.destinations,.destinations label {display:flex;align-items:center;gap:var(--app-space-3);flex-wrap:wrap}
.destinations {margin-bottom:6px;color:var(--app-ink);font-weight:500;font-size:var(--app-text-base)}
.destinations label {cursor:pointer;gap:6px}
.destinations input {margin:0;accent-color:var(--app-ink)}
.paths, .candidate-list { border:1px solid var(--app-line); border-radius:var(--app-radius-lg); overflow:hidden }
.candidate-list{max-height:min(40vh,390px);overflow-y:auto}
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
.issue { color:var(--app-warning-ink, #85501e) }
.discovery-result { font-weight:500; color:var(--app-ink) }
.discovery-result[data-result=passed]{color:var(--app-status-ok)}
.discovery-result:is([data-result=failed], [data-result=unknown], [data-result=unsaved], [data-result=expired]) { color:var(--app-warning-ink, #85501e) }
@container (max-width:460px) {
  .discovery-row { grid-template-columns:minmax(0,1fr); gap:var(--app-space-2) }
  .row-fields { margin-left:22px; flex-wrap:wrap }
  .row-fields select, .row-fields input { flex:1; min-width:88px }
}
</style>
