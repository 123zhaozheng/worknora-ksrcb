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
