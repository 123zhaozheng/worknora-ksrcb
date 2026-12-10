const account = { key: 'userprofile', label: '我的账号', icon: 'user' } as const
const administrative = [
  { key: 'bank-departments', label: '部门与员工', icon: 'usergroup' },
  { key: 'models', label: '知识处理模型', icon: 'control-platform' },
  { key: 'parser', label: '文档解析', icon: 'file-search' },
  { key: 'integration-mcpserver', label: '连接授权', icon: 'link' },
  { key: 'system-audit-log', label: '操作日志', icon: 'history' },
] as const
export type BankSettingsKey = typeof account.key | (typeof administrative)[number]['key']
export function bankSections(systemAdmin: boolean) {
  return systemAdmin ? [account, ...administrative] : [account]
}
export function bankSection(requested: unknown, systemAdmin: boolean): BankSettingsKey {
  return bankSections(systemAdmin).find(item => item.key === requested)?.key ?? account.key
}
