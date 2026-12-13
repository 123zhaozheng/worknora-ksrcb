import type { BankSettings, DocumentNotice, Grant } from '@/api/bankSpace'

const order = ['search_only', 'read', 'download', 'edit']

export function grantConcern(grant: Grant, policy: BankSettings) {
  const level = order.indexOf(grant.level)
  if (grant.subject.type === 'plaza' && level > order.indexOf(policy.plaza_max_level)) return '超过广场权限上限'
  if (grant.subject.type === 'department' && level > order.indexOf(policy.department_default_level)) return '高于部门默认权限'
  return ''
}

export function documentConcerns(review: NonNullable<DocumentNotice['review']>) {
  return { ...review, owner: !!review.owner?.trim() }
}
