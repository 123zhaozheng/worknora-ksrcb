import type { LibrarySummary } from '@/api/bankSpace'
import type { Controlled } from '@/views/knowledge/documentPolicy'

export type SourceDocument = Controlled & {
  id: string
  title?: string
  file_name?: string
  knowledge_base_id: string
  updated_at?: string
  custom_metadata?: Record<string, string>
}
export type Passage = { knowledge_id: string; knowledge_title?: string; chunk_index: number; content: string; id: string }
export type Citation = {
  kb: LibrarySummary
  document: SourceDocument
  passage: Passage
  sentence: string
}

export function sourceSentence(content: string, query: string) {
  const sentences = content.split(/(?<=[。？！?!])|\r?\n/)
    .map(text => text.replace(/^(?:#{1,6}|[-*]|\d+[.、])\s+/, '').trim())
    .filter(text => text.length >= 5 && text.length <= 240 && !/[<>|`]/.test(text) && /[。？！?!.”]$/.test(text))
  return sentences.find(text => text.includes(query)) || sentences[0]
}
