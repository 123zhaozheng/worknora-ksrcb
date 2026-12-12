const levels = ['公开', '内部', '秘密', '机密'] as const
export type Classification = typeof levels[number]

export function classificationOf(source: unknown): Classification | undefined {
  if (!source || typeof source !== 'object') return
  const fields = source as Record<string, unknown>
  const custom = fields.custom_metadata as Record<string, unknown> | undefined
  const value = fields.classification ?? fields.security_level ?? fields['密级'] ?? custom?.classification ?? custom?.['密级']
  return levels.find(level => level === value)
}

export function highestClassification(sources: unknown[]) {
  const labels = sources.map(classificationOf)
  if (labels.includes('机密')) return '机密'
  if (labels.some(label => !label)) return
  return levels.filter(level => labels.includes(level)).at(-1)
}
