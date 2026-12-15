export function validCandidateID(name: string) {
  return name.length <= 100 && /^[\p{L}\p{N}_][\p{L}\p{N}_.:/@+-]*$/u.test(name) &&
    !name.split('/').some(part => !part || part === '.' || part === '..')
}

export type BankCandidate = {
  name: string
  type: 'KnowledgeQA' | 'Embedding' | 'Rerank'
  provider: string
  base: string
  dimension?: number
}
