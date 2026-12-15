import type { Answer } from '@/api/bankSpace'
import type { Controlled } from '@/views/knowledge/documentPolicy'

export type SourceDocument = Controlled & {
  id: string
  title?: string
  file_name?: string
  knowledge_base_id: string
  updated_at?: string
  custom_metadata?: Record<string, string>
}

export type AnswerGovernance = Partial<Pick<
  Answer, 'watermarked' | 'print_restricted' | 'classification' | 'unclassified' | 'mixed'
>>

export function answerGovernance(answer?: Partial<Answer>): AnswerGovernance {
  const result: AnswerGovernance = {}
  if (!answer || typeof answer !== 'object') return result
  if (typeof answer.watermarked === 'boolean') result.watermarked = answer.watermarked
  if (typeof answer.print_restricted === 'boolean') result.print_restricted = answer.print_restricted
  if (typeof answer.classification === 'string') result.classification = answer.classification
  if (typeof answer.unclassified === 'boolean') result.unclassified = answer.unclassified
  if (typeof answer.mixed === 'boolean') result.mixed = answer.mixed
  return result
}

export function applyAnswerGovernance(answer: Answer, governance: AnswerGovernance): Answer {
  const classification = governance.classification !== undefined ? governance.classification : answer.classification
  const merged: Answer = {
    ...answer,
    documents: Array.isArray(answer.documents) ? answer.documents : [],
    citations: Array.isArray(answer.citations) ? answer.citations : [],
    watermarked: Boolean(answer.watermarked || governance.watermarked),
    print_restricted: Boolean(answer.print_restricted || governance.print_restricted),
    unclassified: Boolean(answer.unclassified || governance.unclassified),
    mixed: Boolean(answer.mixed || governance.mixed),
  }
  if (classification !== undefined) merged.classification = classification
  else delete merged.classification
  return merged
}

export function citedSentences(answer?: Answer) {
  if (answer?.outcome !== 'answer' || !Array.isArray(answer.citations) || !Array.isArray(answer.documents)) return []
  return answer.citations.flatMap(citation => {
    if (!citation || typeof citation !== 'object') return []
    const document = answer.documents.find(doc => doc && doc.id === citation.document_id)
    return document && typeof citation.chunk_id === 'string' && citation.chunk_id &&
      typeof citation.sentence === 'string' && citation.sentence.trim()
      ? [{ document, citation }] : []
  })
}

export function rankingNotice(answer?: Answer) {
  switch (answer?.rerank_outcome) {
    case 'disabled': return '管理员已关闭重排，按原检索顺序展示。'
    case 'no_model': return '未配置重排模型，按原检索顺序展示。'
    case 'model_error':
    case 'model_unavailable': return '重排服务暂不可用，已回退到原检索顺序。'
    case 'all_below_threshold': return '候选文档均未达到重排阈值，请补充查询条件。'
    case 'fallback_top1':
    case 'threshold_degraded': return '重排匹配度较低，请核对来源。'
    default: return ''
  }
}

export function missingParts(answer?: Answer) {
  if (answer?.outcome !== 'answer' || !Array.isArray(answer.parts)) return ''
  return answer.parts.flatMap((part, index) =>
    Array.isArray(part?.citations) && part.citations.length ? [] : [`第 ${index + 1} 问`]).join('、')
}
