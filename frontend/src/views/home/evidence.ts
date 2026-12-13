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

export function citedSentences(answer?: Answer) {
  if (answer?.outcome !== 'answer') return []
  return answer.citations.flatMap(citation => {
    const document = answer.documents.find(doc => doc.id === citation.document_id)
    return document && citation.chunk_id && citation.sentence.trim()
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
  if (answer?.outcome !== 'answer') return ''
  return answer.parts?.flatMap((part, index) => part.citations.length ? [] : [`第 ${index + 1} 问`]).join('、') || ''
}
