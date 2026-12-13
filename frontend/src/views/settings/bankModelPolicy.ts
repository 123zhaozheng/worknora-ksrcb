import { computed, onBeforeUnmount, ref, type UnwrapNestedRefs } from 'vue'
import type { ModelConfig } from '@/api/model'
import { get, post, put } from '@/utils/request'

export const purposes = [
  { key: 'text', type: 'KnowledgeQA', label: '对话与摘要', icon: 'chat' },
  { key: 'embedding', type: 'Embedding', label: '向量', icon: 'chart-bubble' },
  { key: 'rerank', type: 'Rerank', label: '重排', icon: 'filter-sort' },
] as const

export type Purpose = typeof purposes[number]
type Defaults = Record<Purpose['key'], string>
type Check = { ok: boolean; at: string; latency_ms: number }
export type ModelPolicy = {
  revision: number
  defaults: Defaults
  checks: Record<string, Check>
  origin: 'bank' | 'builtin'
}
type Reply<T> = { success: boolean; data: T }
export type BankModelState = UnwrapNestedRefs<ReturnType<typeof useBankModelPolicy>>
const admin = '/api/v1/bank/space/admin'
const policyPath = `${admin}/model-policy`

export function modelName(model: ModelConfig) {
  return model.display_name?.trim() || model.name
}

export function modelStatus(status?: string) {
  switch (status) {
    case 'active': return '已启用'
    case 'disabled':
    case 'inactive': return '已停用'
    case 'downloading': return '下载中'
    case 'download_failed': return '下载失败'
    default: return '状态未知'
  }
}

export function connectionLabel(address: string) {
  if (!address) return '默认连接'
  try {
    return new URL(address).host || '自定义连接'
  } catch {
    return '自定义连接'
  }
}

export function groupConnections<T extends { provider: string; baseUrl: string; source: string }>(models: T[]) {
  const connections = new Map<string, T[]>()
  for (const model of models) {
    const key = JSON.stringify([model.provider, model.source, model.baseUrl.trim()])
    const group = connections.get(key)
    if (group) group.push(model)
    else connections.set(key, [model])
  }
  const counts = new Map<string, number>()
  return Array.from(connections.values(), (items, index) => {
    const first = items[0]
    const host = connectionLabel(first.baseUrl)
    const label = JSON.stringify([first.provider, first.source, host])
    const number = (counts.get(label) ?? 0) + 1
    counts.set(label, number)
    return { key: String(index), items, host: number > 1 ? `${host} · 连接 ${number}` : host }
  })
}

function validCheck(check?: Check) {
  return check && typeof check.ok === 'boolean' && Number.isFinite(Date.parse(check.at)) &&
    Number.isFinite(check.latency_ms) && check.latency_ms >= 0
}

function readPolicy(reply: Reply<ModelPolicy>) {
  const policy = reply?.data
  if (reply?.success !== true || !policy || !Number.isSafeInteger(policy.revision) || policy.revision < 0 ||
      !['bank', 'builtin'].includes(policy.origin) || !purposes.every(item => typeof policy.defaults?.[item.key] === 'string')) {
    throw new Error()
  }
  return { ...policy, checks: Object.fromEntries(Object.entries(policy.checks ?? {}).filter(([, check]) => validCheck(check))) }
}

export function useBankModelPolicy(isAdmin: () => boolean, models: () => ModelConfig[]) {
  const policy = ref<ModelPolicy>()
  const draft = ref<Defaults>({ text: '', embedding: '', rerank: '' })
  const error = ref('')
  const loading = ref(false)
  const saving = ref(false)
  const checking = ref(new Set<string>())
  const failed = ref(new Set<string>())
  let generation = 0
  const busy = computed(() => saving.value || loading.value || checking.value.size > 0)
  const changes = computed(() => policy.value ? purposes.filter(item => draft.value[item.key] !== policy.value!.defaults[item.key]) : [])
  const needsCheck = computed(() => policy.value?.revision === 0
    ? purposes.filter(item => draft.value[item.key] || policy.value?.defaults[item.key]) : changes.value)
  const canSave = computed(() => isAdmin() && !busy.value && !error.value && changes.value.length > 0 &&
    needsCheck.value.every(item => models().some(model => model.id === draft.value[item.key] && eligible(item, model))))

  function eligible(item: Purpose, model: ModelConfig) {
    return !!model.id && model.type === item.type && model.is_builtin === true && model.status === 'active' &&
      !checking.value.has(model.id) && !failed.value.has(model.id) && policy.value?.checks[model.id]?.ok === true
  }

  function accept(next: ModelPolicy) {
    policy.value = next
    draft.value = { ...next.defaults }
    error.value = ''
    failed.value.clear()
  }

  function reset() {
    generation++
    policy.value = undefined
    draft.value = { text: '', embedding: '', rerank: '' }
    checking.value.clear()
    failed.value.clear()
    error.value = ''
    loading.value = saving.value = false
  }
  onBeforeUnmount(reset)

  async function load() {
    const previous = policy.value
    const pending = changes.value.length && !error.value ? { ...draft.value } : undefined
    reset()
    if (!isAdmin()) return
    const turn = generation
    loading.value = true
    try {
      const result = readPolicy(await get<Reply<ModelPolicy>>(policyPath))
      if (turn !== generation || !isAdmin()) return
      accept(result)
      if (pending && previous?.revision === result.revision &&
          purposes.every(item => previous.defaults[item.key] === result.defaults[item.key])) {
        draft.value = pending
      }
    } catch {
      if (turn === generation) error.value = '无法读取全行默认配置，请重新加载。'
    } finally {
      if (turn === generation) loading.value = false
    }
  }

  async function check(id: string) {
    if (!isAdmin() || !policy.value || error.value || saving.value || checking.value.has(id) ||
        !models().some(model => model.id === id && purposes.some(item => item.type === model.type))) return
    const turn = generation
    checking.value.add(id)
    failed.value.delete(id)
    try {
      const reply = await post<Reply<Check>>(`${admin}/model-check`, { id })
      if (turn !== generation || !isAdmin()) return
      if (reply?.success !== true || !validCheck(reply.data)) throw new Error()
      policy.value.checks[id] = reply.data
    } catch {
      if (turn === generation) failed.value.add(id)
    } finally {
      if (turn === generation) checking.value.delete(id)
    }
  }

  async function save() {
    if (!canSave.value || !policy.value) return false
    const turn = generation
    saving.value = true
    try {
      const body = { revision: policy.value.revision, defaults: { ...draft.value } }
      const next = readPolicy(await put<Reply<ModelPolicy>>(policyPath, body))
      if (turn !== generation || !isAdmin()) return false
      accept(next)
      return true
    } catch (reason: any) {
      if (turn === generation) error.value = reason?.status === 409 || reason?.$httpStatus === 409
        ? '全行配置已被其他管理员更新，请重新加载后再选择。'
        : '未能确认保存结果，请重新加载并核对默认模型和检测状态。'
      return false
    } finally {
      if (turn === generation) saving.value = false
    }
  }

  return { policy, draft, loading, saving, error, checking, failed, busy, changes, canSave, eligible, load, reset, save, check }
}
