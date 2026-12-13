import type { ModelProviderOption } from '@/api/initialization'
import type { ModelConfig } from '@/api/model'

export const purposes = { KnowledgeQA: '对话与摘要', Embedding: '向量', Rerank: '重排' } as const
export type Purpose = keyof typeof purposes
export const paths = { KnowledgeQA: '/chat/completions', Embedding: '/embeddings', Rerank: '/rerank' }
export const compatibleProviders = new Set(['generic', 'openai', 'deepseek', 'openrouter', 'siliconflow', 'zhipu'])
const kinds = { KnowledgeQA: 'chat', Embedding: 'embedding', Rerank: 'rerank' }

export type Candidate = {
  name: string
  selected: boolean
  type: Purpose | ''
  dimension: number | ''
  source: '在线' | '目录' | '手动'
  hint: string
  unsupported: boolean
  checked?: string
  error?: string
  result: '' | 'saving' | 'checking' | 'passed' | 'failed' | 'unknown' | 'unsaved' | 'expired'
}

export function availablePurposes(provider?: ModelProviderOption) {
  return (Object.keys(purposes) as Purpose[]).filter(type =>
    !provider || provider.modelTypes.includes(kinds[type]))
}

export function draftCandidate(name: string, source: Candidate['source'], provider?: ModelProviderOption, declared?: string): Candidate {
  const allowed = availablePurposes(provider)
  const entries = provider?.models?.filter(entry => entry.id === name) || []
  const evidence = new Set(entries.map(entry => entry.type))
  if (declared) evidence.add(declared)
  const unsupported = evidence.size > 0 && !allowed.some(item => evidence.has(kinds[item]))
  const type = evidence.size === 1 ? allowed.find(item => evidence.has(kinds[item])) || '' : ''
  const dimension = type === 'Embedding' && entries.length === 1 ? entries[0].dimension || '' : ''
  let hint = '用途待确认'
  if (unsupported) hint = '不适用于三项默认用途'
  else if (type) hint = declared ? '网关声明' : '目录匹配'
  else if (evidence.size) hint = '请核对用途'
  else if (/rerank|re-rank|重排/i.test(name)) hint = '可能是重排'
  else if (/embed|vector|向量/i.test(name)) hint = '可能是向量'
  return { name, source, type, dimension, hint, unsupported, selected: false, result: '' }
}

export function candidateSignature(row: Candidate) {
  return JSON.stringify([row.name, row.type, row.type === 'Embedding' ? row.dimension : null])
}

export function validCandidateID(name: string) {
  return name.length <= 100 && /^[\p{L}\p{N}_][\p{L}\p{N}_.:/@+-]*$/u.test(name) &&
    !name.split('/').some(part => !part || part === '.' || part === '..')
}

export type BankCandidate = {
  name: string
  type: Purpose
  provider: string
  base: string
  dimension?: number
}

export function bankCandidate(row: Candidate, provider: string, base: string): BankCandidate {
  if (!row.type || row.unsupported || row.checked !== candidateSignature(row) || !validCandidateID(row.name) ||
      !compatibleProviders.has(provider) || !/^https?:\/\/[a-zA-Z0-9.:[\]-]+(?:\/[a-zA-Z0-9._~/-]+)?$/.test(base)) {
    throw new Error('请重新检测已选模型。')
  }
  const item: BankCandidate = { name: row.name, type: row.type, provider, base }
  if (row.type === 'Embedding') {
    if (!row.dimension || !Number.isInteger(row.dimension) || row.dimension < 128 || row.dimension > 4096) {
      throw new Error('请核对实测向量维度。')
    }
    item.dimension = row.dimension
  }
  return item
}

export function matchesBuiltin(item: BankCandidate, model: ModelConfig) {
  const params = model.parameters
  return !!model.id && model.is_builtin === true && model.source === 'remote' && model.name === item.name &&
    model.type === item.type && params.provider === item.provider && params.base_url?.replace(/\/$/, '') === item.base &&
    (item.type !== 'Embedding' || params.embedding_parameters?.dimension === item.dimension)
}
