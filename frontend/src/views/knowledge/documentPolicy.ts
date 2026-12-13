import type { Governance } from '@/api/bankGovernance'

// Matches types.DocumentPolicy. The scope flag only makes sense with at least one feature.
export const DATES = 1, VERSIONS = 2, REVIEW = 4, ALL_FILES = 8
export const POLICY_FEATURES = DATES | VERSIONS | REVIEW
export const policyPresets = [
  { value: DATES, label: '时效资料', icon: 'calendar' },
  { value: POLICY_FEATURES, label: '制度规范', icon: 'file-paste' },
  { value: 0, label: '关闭', icon: 'close-circle' },
]
export const features = [
  { bit: DATES, label: '有效期管理', icon: 'calendar', help: '识别生效和失效日期，提前提醒，过期后退出默认检索。' },
  { bit: VERSIONS, label: '版本管理', icon: 'history', help: '关联新旧文件，保留历史原件，按生效日切换版本。' },
  { bit: REVIEW, label: '入库复核', icon: 'task-checked', help: '由另一位可编辑成员核对文件，复核通过后读者才能查到。' },
]
export function policySummary(policy: number) {
  const active = features.filter(f => policy & f.bit)
  if (!active.length) return { label: '未开启', scope: '' }
  const label = active.length === 1 ? active[0].label : '已开 ' + active.length + ' 项'
  return { label, scope: policy & ALL_FILES ? '全库统一' : '按文档选择' }
}
export function describePolicy(policy: number) {
  const { label, scope } = policySummary(policy)
  return scope ? `${label} · ${scope}` : '有效期、版本管理、入库复核'
}

export function governanceErrors(settings: Governance) {
  const owner = settings.review_owner.trim()
  return {
    owner: settings.review && !owner ? '请填写责任人显示名。'
      : settings.review && Array.from(owner).length > 64 ? '责任人显示名最多 64 个字符。' : '',
    days: settings.review && (!Number.isInteger(settings.review_days) || settings.review_days < 1 || settings.review_days > 3650)
      ? '复核周期须为 1 至 3650 之间的整数。' : '',
    output: settings.output && !settings.restrict_download && !settings.restrict_print && !settings.watermark
      ? '请至少选择一项输出规则。' : '',
  }
}

export interface Controlled {
  document_state?: string
  document_features?: number
  effective_from?: string
  valid_through?: string
  replaced_on?: string
  document_term?: string
  details?: { term?: string }
}
export function bankDate(now = Date.now()) {
  return new Date(now + 8 * 3600000).toISOString().slice(0, 10)
}
export function documentStatus(d: Controlled, today = bankDate()) {
  switch (d.document_state) {
    case 'pending': case 'suggested': return '待确认'
    case 'review': return '待复核'
    case 'withdrawn': return '已废止'
    case 'approved':
      if (d.replaced_on && d.replaced_on <= today) return '已被替代'
      if (d.valid_through && d.valid_through < today) return '已失效'
      if (d.effective_from && d.effective_from > today) return '待生效'
      if (d.valid_through && Date.parse(d.valid_through) - Date.parse(today) <= 30 * 86400000) return '即将到期'
      if ((d.document_term || d.details?.term) === 'unknown') return '效期未明确'
      return (d.document_features || 0) & (DATES | VERSIONS) ? '现行有效' : '已复核'
    default: return ''
  }
}
