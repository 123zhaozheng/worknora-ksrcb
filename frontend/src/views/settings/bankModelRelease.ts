import type { BankCandidate } from './bankModelCandidates'

export type ReleaseItem = BankCandidate & { id: string }

export function mergeCandidates(current: ReleaseItem[], incoming: BankCandidate[]) {
  const result = current.slice()
  for (const item of incoming) {
    if (result.some(previous => previous.name === item.name && previous.provider === item.provider &&
        previous.type === item.type && previous.base === item.base && previous.dimension === item.dimension)) continue
    const bytes = crypto.getRandomValues(new Uint8Array(16))
    const suffix = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
    result.push({ ...item, id: `bank-${item.type.toLowerCase()}-${suffix}` })
  }
  return result
}

export function additions(items: ReleaseItem[]) {
  return items.map(item => [
    `  - id: ${JSON.stringify(item.id)}`,
    `    type: ${item.type}`,
    '    source: remote',
    '    is_default: false',
    `    name: ${JSON.stringify(item.name)}`,
    '    parameters:',
    `      provider: ${JSON.stringify(item.provider)}`,
    `      base_url: ${JSON.stringify(item.base)}`,
    ...(item.type === 'Embedding' ? ['      embedding_parameters:', `        dimension: ${item.dimension}`] : []),
  ].join('\n') + '\n').join('')
}
