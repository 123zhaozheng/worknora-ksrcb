import { onBeforeUnmount, shallowReactive } from 'vue'
import { selectInitialModelId, type ModelDefaultCandidate } from '../../utils/modelDefaults'

type LibraryModel = ModelDefaultCandidate & { is_builtin?: boolean }

export function libraryModelId(models: readonly LibraryModel[], type: 'Embedding' | 'KnowledgeQA') {
  const matching = models.filter(model => model.type === type)
  const workspace = matching.filter(model => model.default_for?.includes(type))
  const shared = matching.filter(model => model.is_builtin)
  const defaults = shared.filter(model => model.is_default)
  const candidates = workspace.length ? workspace : defaults.length ? defaults : shared.filter(model => model.status === 'active')
  if (candidates.length !== 1 || candidates[0].status !== 'active') return null
  return selectInitialModelId(candidates, type)
}

const sources = {
  workspace: '工作区默认', builtin: '内置默认', single: '唯一可用', bound: '本库绑定',
  tenant: '工作区指定', auto: '自动选择', bank: '全行默认', missing: '未配置', unavailable: '不可用',
  disabled: '已关闭',
}
const labels = { text: '文本', embedding: '向量', rerank: '提问时重排' }
const slots = ['text', 'embedding', 'rerank'] as const
type ModelSlot = { id?: string; name?: string; provider?: string; dimension?: number; source: keyof typeof sources; error?: string }
export type ModelUsage = Record<typeof slots[number], ModelSlot>
type ModelScope = 'personal' | { department_id: string } | { kb_id: string }

function unavailable(slot: ModelSlot) {
  return slot.source === 'missing' || slot.source === 'unavailable' || !!slot.error
}

export function modelRows(usage: ModelUsage) {
  return slots.map(key => {
    const slot = usage[key]
    return {
      label: labels[key],
      provider: slot.provider,
      name: slot.name || (unavailable(slot) ? '—' : '已配置'),
      dimension: key === 'embedding' && slot.dimension && slot.dimension > 0 ? `${slot.dimension} 维` : '',
      source: slot.error && slot.source !== 'missing' ? '不可用' : sources[slot.source],
      unavailable: unavailable(slot),
    }
  })
}

function changedSlots(before: ModelUsage, after: ModelUsage) {
  return slots.filter(key => {
    const prev = before[key], next = after[key]
    return prev.id !== next.id || prev.source !== next.source || prev.name !== next.name || prev.provider !== next.provider ||
      prev.dimension !== next.dimension || unavailable(prev) !== unavailable(next)
  }).map(key => labels[key])
}

export function useLibraryModels(get: typeof import('@/utils/request').get) {
  const models = shallowReactive({
    usage: undefined as ModelUsage | undefined,
    loading: false, failed: false, change: '',
    missingRequired: [] as string[],
    get blocked(): string {
      return this.missingRequired.length ? `${this.missingRequired.join('、')}模型未就绪，请联系管理员。` : ''
    },
    load, refresh, reset,
  })
  let scope: ModelScope | undefined
  let pending: AbortController | undefined
  let timer: ReturnType<typeof setTimeout> | undefined

  function reset() {
    clearTimeout(timer)
    pending?.abort()
    scope = undefined
    models.usage = undefined
    models.loading = models.failed = false
    models.change = ''
    models.missingRequired = []
  }
  onBeforeUnmount(reset)

  function load(target: ModelScope) {
    reset()
    scope = target
    return refresh()
  }

  async function refresh(submitting = false): Promise<ModelUsage | undefined> {
    if (!scope || models.loading) return
    clearTimeout(timer)
    const controller = new AbortController()
    pending = controller
    const query = scope === 'personal' ? '' : 'kb_id' in scope
      ? `?kb_id=${encodeURIComponent(scope.kb_id)}` : `?department_id=${encodeURIComponent(scope.department_id)}`
    models.loading = true
    models.failed = false
    if (submitting) models.change = ''
    try {
      const reply = await get<{ success: boolean; data: ModelUsage }>(`/api/v1/bank/space/model-usage${query}`, {
        signal: controller.signal,
      })
      if (controller.signal.aborted) return
      const next = reply?.data
      if (reply?.success !== true || !next || !slots.every(key => Object.hasOwn(sources, next[key]?.source))) {
        throw new Error()
      }
      const changes = models.usage ? changedSlots(models.usage, next) : []
      models.usage = next
      if (scope === 'personal' || 'department_id' in scope) {
        const missing = slots.filter(key => key !== 'rerank' &&
          (unavailable(next[key]) || (scope === 'personal' && !next[key].id?.trim())))
        models.missingRequired = missing.map(key => labels[key])
        if (changes.length) models.change = `${changes.join('、')}模型已变化，请核对后再创建。`
      }
      timer = setTimeout(() => void refresh(), 60_000)
      if (!models.blocked && !models.change) return next
    } catch {
      if (controller.signal.aborted) return
      models.usage = undefined
      models.change = ''
      models.missingRequired = []
      models.failed = true
    } finally {
      if (!controller.signal.aborted) models.loading = false
    }
  }

  return models
}
