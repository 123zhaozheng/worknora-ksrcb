import { ref } from 'vue'
import type { Citation } from './evidence'

export type Feedback = '有帮助' | '需改进'
export type RetrievedFile = { id: string; title: string; library: string }
export type AnswerRecord = {
  id: number
  question: string
  time: string
  documents: RetrievedFile[]
  answer: string
  citations: { file: string; documentId: string; chunk: string }[]
  feedback?: Feedback
  watermarked: boolean
}
export const answerHistory = ref<AnswerRecord[]>([])
let sequence = 0

export function recordAnswer(question: string, retrieved: RetrievedFile[], citations: Citation[]) {
  const id = ++sequence
  const documents = [...new Map(retrieved.map(item => [item.id, item])).values()]
  answerHistory.value.unshift({
    id, question, documents, time: new Date().toLocaleString('zh-CN', { hour12: false }),
    answer: citations.map((item, index) => `${item.sentence} [${index + 1}]`).join('\n'),
    citations: citations.map(item => ({
      file: item.document.title || item.document.file_name || item.document.id,
      documentId: item.document.id, chunk: item.passage.id,
    })),
    watermarked: citations.some(item => item.kb.watermark),
  })
  answerHistory.value.splice(50)
  return id
}

export function clearAnswers() {
  answerHistory.value = []
}
