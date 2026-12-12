import type { BankSettings, Grant } from '@/api/bankSpace'
import type { SourceDocument } from '@/views/home/evidence'
import { reviewDates } from '../../../components/bank/reviewDates.ts'

const order = ['search_only', 'read', 'download', 'edit']

export function grantConcern(grant: Grant, policy: BankSettings) {
  const level = order.indexOf(grant.level)
  if (grant.subject.type === 'plaza' && level > order.indexOf(policy.plaza_max_level)) return '超过广场权限上限'
  if (grant.subject.type === 'department' && level > order.indexOf(policy.department_default_level)) return '高于部门默认权限'
  return ''
}

export function documentConcerns(file: SourceDocument, today: string) {
  const fields = file.custom_metadata ?? {}
  const { last, next } = reviewDates(fields)
  const overdue = next ? next < today : !!last && Date.parse(today) - Date.parse(last) > 365 * 86400000
  const owner = [fields.responsible_person, fields.responsible_user_id, fields.owner, fields.owner_id, fields['责任人']]
    .some(value => typeof value === 'string' && !!value.trim())
  return { owner, last, next, overdue }
}
