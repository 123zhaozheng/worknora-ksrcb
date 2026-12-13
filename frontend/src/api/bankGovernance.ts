import { shallowRef } from 'vue'
import { get } from '@/utils/request'
import { bankSpace } from './bankSpace'

export type Governance = {
  revision: number
  classification: boolean
  sensitive: boolean
  review: boolean
  review_owner: string
  review_days: number
  output: boolean
  restrict_download: boolean
  restrict_print: boolean
  watermark: boolean
}

export type LibraryGovernance = { policy: number; governance: Governance; labels: string[] }
export type GovernanceChange = { policy: number; governance: Governance; expected: number; scan: boolean }

const BASE = '/api/v1/bank/space'
const flags = ['classification', 'sensitive', 'review', 'output', 'restrict_download', 'restrict_print', 'watermark'] as const
export const governanceSaved = shallowRef<{ kbId: string; queued: number }>()

export const bankGovernance = {
  async get(kb: string, signal?: AbortSignal): Promise<LibraryGovernance> {
    const reply = await get<{ success: boolean; data: LibraryGovernance; message?: string }>(
      `${BASE}/libraries/${encodeURIComponent(kb)}/governance`, { signal },
    )
    const config = reply?.data?.governance
    const labels = reply?.data?.labels
    if (reply?.success !== true || !Number.isInteger(reply.data?.policy) || !config ||
        !Array.isArray(labels) || !labels.length || labels.some(label => typeof label !== 'string' || !label.trim()) ||
        !Number.isInteger(config.revision) || !Number.isInteger(config.review_days) ||
        typeof config.review_owner !== 'string' || flags.some(key => typeof config[key] !== 'boolean')) {
      throw new Error(reply?.message || '无法读取文档治理设置，请重试。')
    }
    return reply.data
  },
  changePolicy: (kb: string, body: GovernanceChange) => bankSpace.changePolicy(kb, body),
}
